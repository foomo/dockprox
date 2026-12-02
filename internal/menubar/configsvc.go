package menubar

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/foomo/dockprox/pkg/config"
	"github.com/foomo/dockprox/pkg/config/yamledit"
	"github.com/foomo/dockprox/pkg/supervisor"
	"github.com/pkg/errors"
)

// Event names the window listens to.
const (
	// EventConfigChanged carries an Applied after the config file was
	// applied.
	EventConfigChanged = "config:changed"
	// EventStatus carries a StatusView after every controller change.
	EventStatus = "status"
)

// controller is the part of ProxyController the config window uses.
type controller interface {
	PlanApply(cfg *config.Config) (supervisor.Plan, Cost)
	ApplyBytes(b []byte, source string) (ApplyResult, error)
	Subscribe(fn func(Status)) func()
	Snapshot() Status
}

// Draft is the config the window edits: the file's raw config, without
// defaults, as JSON.
type Draft struct {
	Config json.RawMessage `json:"config"`
	// Hash is the lowercase hex SHA-256 of the file bytes the draft was
	// loaded from.
	Hash string `json:"hash"`
	// Renames maps an upstream's original name to its current name.
	Renames map[string]string `json:"renames,omitempty"`
}

// Preview is what saving a draft would change in the running proxy.
type Preview struct {
	Summary string     `json:"summary"`
	Cost    []CostItem `json:"cost"`
	// Stopped is set while the proxy is not running; nothing to preview.
	Stopped bool `json:"stopped"`
}

// SaveResult is the outcome of Save or SetLogLevel. At most one of
// Errors, ChangedOnDisk and Confirm is set; then nothing was written.
type SaveResult struct {
	// Errors lists validation errors.
	Errors []config.FieldError `json:"errors,omitempty"`
	// ChangedOnDisk is set when the file changed since the draft was
	// loaded; the window reloads.
	ChangedOnDisk bool `json:"changedOnDisk,omitempty"`
	// Confirm lists the sessions the save would cut that were not
	// acknowledged.
	Confirm []CostItem `json:"confirm,omitempty"`
	// Hash is the hash of the file after the save. It equals the draft's
	// hash when the save changed nothing.
	Hash string `json:"hash,omitempty"`
}

// Applied is the payload of config:changed: the outcome of applying the
// config file.
type Applied struct {
	// Hash is the hash of the applied file bytes; empty in a StatusView.
	Hash    string `json:"hash,omitempty"`
	Source  string `json:"source"`
	Summary string `json:"summary"`
	// Error is set when nothing was applied, such as for a parse error.
	Error     string        `json:"error,omitempty"`
	Items     []AppliedItem `json:"items,omitempty"`
	Cut       []CostItem    `json:"cut,omitempty"`
	Discarded bool          `json:"discarded,omitempty"`
}

// AppliedItem is one part of an apply that failed.
type AppliedItem struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Action string `json:"action"`
	Error  string `json:"error,omitempty"`
}

// StatusView is the payload of status and the result of Status.
type StatusView struct {
	State string `json:"state"`
	// LastError is why the last start failed; LastFailure classifies it.
	LastError   string   `json:"lastError,omitempty"`
	LastFailure *Failure `json:"lastFailure,omitempty"`
	ConfigError string   `json:"configError,omitempty"`
	LastApply   *Applied `json:"lastApply,omitempty"`
	// AppliedAt is when the running config was applied, by Start or a
	// later live change, as RFC 3339; empty unless running.
	AppliedAt string `json:"appliedAt,omitempty"`
	// ListenAddr is the proxy's bound address while running, else the
	// file's listen address.
	ListenAddr  string `json:"listenAddr,omitempty"`
	ConfigPath  string `json:"configPath"`
	Autoconnect bool   `json:"autoconnect"`
	// FromFile is set when the connections below come from the config file
	// because the proxy is not running; they then carry no state.
	FromFile  bool           `json:"fromFile,omitempty"`
	Upstreams []UpstreamView `json:"upstreams"`
	Forwards  []ForwardView  `json:"forwards"`
	Proxies   []ProxyView    `json:"proxies"`
	Tunnels   []TunnelView   `json:"tunnels"`
}

// UpstreamView is an ssh or openconnect upstream in a StatusView.
type UpstreamView struct {
	Name string `json:"name"`
	Type string `json:"type"`
	// Target is the ssh host or the VPN server.
	Target string `json:"target,omitempty"`
	// State is a sshclient.ConnState name; empty when FromFile.
	State string `json:"state,omitempty"`
	// Error is the last failed connect, cleared by a successful one and by
	// a disconnect; Failure classifies it.
	Error   string   `json:"error,omitempty"`
	Failure *Failure `json:"failure,omitempty"`
}

// ForwardView is a forward upstream's fixed dial target in a StatusView.
// Whether it answers comes from ControlService.ProbeForwards.
type ForwardView struct {
	Name string `json:"name"`
	Addr string `json:"addr"`
}

// ProxyView is a socks5 or http upstream in a StatusView. It has no state.
type ProxyView struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Addr string `json:"addr,omitempty"`
}

// TunnelView is a listener in a StatusView.
type TunnelView struct {
	Listen   string `json:"listen"`
	Upstream string `json:"upstream,omitempty"`
	Target   string `json:"target,omitempty"`
	// State is a TunnelState name; empty when FromFile.
	State string `json:"state,omitempty"`
	// Error is the last failed bind; Failure classifies it.
	Error   string   `json:"error,omitempty"`
	Failure *Failure `json:"failure,omitempty"`
	// Addr is the bound address while listening.
	Addr string `json:"addr,omitempty"`
	// Held is set while the user keeps it stopped.
	Held bool `json:"held,omitempty"`
}

// ConfigHooks are the Go-side hooks of a ConfigService. They are values,
// not methods, so the window cannot call them.
type ConfigHooks struct {
	// OnChange applies new config file bytes; the watcher calls it.
	OnChange func([]byte)
	// NoWatcher makes Save apply the file itself; main calls it when the
	// watcher could not start.
	NoWatcher func()
}

// ConfigService is the window's access to the config file. Save writes the
// file and does not apply it: the watcher reports the write, and OnChange
// applies it.
type ConfigService struct {
	ctrl controller
	path string
	emit emitter

	mu        sync.Mutex
	written   string // hash of the bytes Save last wrote
	noWatcher bool
}

// NewConfigService returns the service for the config at path and its
// hooks. It sends a status event on every controller change.
func NewConfigService(ctrl controller, path string, e emitter) (*ConfigService, ConfigHooks) {
	s := &ConfigService{ctrl: ctrl, path: path, emit: e}

	ctrl.Subscribe(func(st Status) { e.Emit(EventStatus, s.statusView(st)) })

	return s, ConfigHooks{OnChange: s.onChange, NoWatcher: s.setNoWatcher}
}

// Status returns the current status, as the status event carries it.
func (s *ConfigService) Status() StatusView {
	return s.statusView(s.ctrl.Snapshot())
}

// Load reads the config file as a draft.
func (s *ConfigService) Load() (Draft, error) {
	src, err := os.ReadFile(s.path)
	if err != nil {
		return Draft{}, errors.Wrap(err, "read config")
	}

	raw, err := config.LoadRawBytes(src)
	if err != nil {
		return Draft{}, err
	}

	b, err := json.Marshal(raw)
	if err != nil {
		return Draft{}, errors.Wrap(err, "encode config")
	}

	return Draft{Config: b, Hash: hashOf(src)}, nil
}

// Schema returns the config's JSON schema, which drives the forms.
func (s *ConfigService) Schema() (json.RawMessage, error) {
	b, err := json.Marshal(config.Schema())

	return b, errors.Wrap(err, "encode schema")
}

// Validate returns every validation error of the draft, with defaults
// applied as the loader applies them. The error is set only for a draft
// that does not decode.
func (s *ConfigService) Validate(d Draft) ([]config.FieldError, error) {
	cfg, err := decodeDraft(d)
	if err != nil {
		return nil, err
	}

	return config.WithDefaults(cfg).ValidateAll(), nil
}

// Preview reports what saving the draft would change in the running proxy
// and which sessions it would cut.
func (s *ConfigService) Preview(d Draft) (Preview, error) {
	if s.ctrl.Snapshot().State != StateRunning {
		return Preview{Stopped: true}, nil
	}

	cfg, err := decodeDraft(d)
	if err != nil {
		return Preview{}, err
	}

	full := config.WithDefaults(cfg)
	if err := full.Validate(); err != nil {
		return Preview{}, err
	}

	plan, cost := s.ctrl.PlanApply(full)

	return Preview{Summary: plan.Summary(), Cost: cost.Sessions}, nil
}

// Save validates the draft and writes it to the config file, keeping the
// file's comments and formatting. ack names the upstreams whose sessions
// the user agreed to cut. Save writes nothing when the draft is invalid,
// the file changed since the draft was loaded, or a session not in ack
// would be cut.
func (s *ConfigService) Save(d Draft, ack []string) (SaveResult, error) {
	next, err := decodeDraft(d)
	if err != nil {
		return SaveResult{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	return s.saveLocked(d.Hash, func(*config.Config) *config.Config { return next }, d.Renames, ack)
}

// SetLogLevel writes level as the file's logLevel and changes nothing
// else. hash is the draft's hash; a stale one returns ChangedOnDisk.
func (s *ConfigService) SetLogLevel(level, hash string) (SaveResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.saveLocked(hash, func(old *config.Config) *config.Config {
		next := *old
		next.LogLevel = level

		return &next
	}, nil, nil)
}

// PinHostKey writes fingerprint as the ssh upstream's hostKey and changes
// nothing else, so its next connect trusts that key. hash is the draft's
// hash; a stale one returns ChangedOnDisk. Rebuilding the upstream cuts
// its session, which the caller asked for.
func (s *ConfigService) PinHostKey(name, fingerprint, hash string) (SaveResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var missing error

	res, err := s.saveLocked(hash, func(old *config.Config) *config.Config {
		u, ok := old.Upstreams[name]
		if !ok || u.Type != config.UpstreamSSH {
			missing = errors.Errorf("upstream %q: not an ssh upstream in the file", name)
			return old
		}

		u.HostKey = fingerprint
		next := *old
		next.Upstreams = maps.Clone(old.Upstreams)
		next.Upstreams[name] = u

		return &next
	}, nil, []string{name})

	if missing != nil {
		return SaveResult{}, missing
	}

	return res, err
}

// OpenConfigFile opens the config file in the default text editor.
func (s *ConfigService) OpenConfigFile() error {
	cmd := exec.CommandContext(context.Background(), "open", "-t", s.path) //nolint:gosec // the app's own config path

	return errors.Wrap(cmd.Start(), "open config file")
}

// saveLocked runs the Save steps on the config edit returns for the file's
// current raw config.
func (s *ConfigService) saveLocked(
	hash string,
	edit func(old *config.Config) *config.Config,
	renames map[string]string,
	ack []string,
) (SaveResult, error) {
	src, err := os.ReadFile(s.path)
	if err != nil {
		return SaveResult{}, errors.Wrap(err, "read config")
	}

	// Stale check first: rendering against a file the draft was not
	// loaded from would be wrong.
	if hashOf(src) != hash {
		return SaveResult{ChangedOnDisk: true}, nil
	}

	old, err := config.LoadRawBytes(src)
	if err != nil {
		return SaveResult{}, err
	}

	next := edit(old)
	full := config.WithDefaults(next)

	// 1. Validate.
	if errs := full.ValidateAll(); len(errs) > 0 {
		return SaveResult{Errors: errs}, nil
	}

	// 2. Render, and check the bytes load back as the draft.
	out, err := yamledit.Apply(src, old, next, renames)
	if err != nil {
		return SaveResult{}, err
	}

	if bytes.Equal(out, src) {
		return SaveResult{Hash: hash}, nil
	}

	back, err := config.LoadRawBytes(out)
	if err != nil {
		return SaveResult{}, errors.Wrap(err, "round-trip")
	}

	if !sameConfig(back, next) {
		return SaveResult{}, errors.New("round-trip: the written file would not load as the draft")
	}

	// 3. Cost check.
	if s.ctrl.Snapshot().State == StateRunning {
		_, cost := s.ctrl.PlanApply(full)

		var confirm []CostItem

		for _, it := range cost.Sessions {
			if !slices.Contains(ack, it.Upstream) {
				confirm = append(confirm, it)
			}
		}

		if len(confirm) > 0 {
			return SaveResult{Confirm: confirm}, nil
		}
	}

	// 4. Write.
	if err := yamledit.WriteFile(s.path, out); err != nil {
		return SaveResult{}, err
	}

	s.written = hashOf(out)

	if s.noWatcher {
		s.apply(out, "window")
	}

	// 5. Report; the apply result follows with config:changed.
	return SaveResult{Hash: s.written}, nil
}

// onChange applies the bytes the watcher reports. Its source is "window"
// for the bytes Save last wrote and "watch" for any other write.
func (s *ConfigService) onChange(b []byte) {
	s.mu.Lock()
	source := "watch"

	if hashOf(b) == s.written {
		source = "window"
	}
	s.mu.Unlock()

	s.apply(b, source)
}

func (s *ConfigService) setNoWatcher() {
	s.mu.Lock()
	s.noWatcher = true
	s.mu.Unlock()
}

// apply applies b and sends config:changed.
func (s *ConfigService) apply(b []byte, source string) {
	res, err := s.ctrl.ApplyBytes(b, source)

	a := applied(res)
	a.Hash = hashOf(b)
	a.Source = source

	if err != nil {
		a.Error = err.Error()
	}

	s.emit.Emit(EventConfigChanged, a)
}

func applied(res ApplyResult) Applied {
	a := Applied{
		Source:    res.Source,
		Summary:   res.Summary,
		Cut:       res.Cut,
		Discarded: res.Discarded,
	}

	for _, it := range res.Items {
		ai := AppliedItem{Kind: it.Kind, Name: it.Name, Action: it.Action}
		if it.Err != nil {
			ai.Error = it.Err.Error()
		}

		a.Items = append(a.Items, ai)
	}

	return a
}

// statusView converts st. While the proxy is not running, st has no
// config, so the listen address and the connections come from the file.
func (s *ConfigService) statusView(st Status) StatusView {
	v := StatusView{
		State:       st.State.String(),
		ListenAddr:  st.ListenAddr,
		ConfigPath:  st.ConfigPath,
		Autoconnect: st.Autoconnect,
		Upstreams:   []UpstreamView{},
		Forwards:    []ForwardView{},
		Proxies:     []ProxyView{},
		Tunnels:     []TunnelView{},
	}

	if st.LastError != nil {
		f := Classify(st.LastError)
		v.LastError, v.LastFailure = st.LastError.Error(), &f
	}

	if st.ConfigError != nil {
		v.ConfigError = st.ConfigError.Error()
	}

	if !st.LastApply.At.IsZero() {
		a := applied(st.LastApply)
		v.LastApply = &a
		v.AppliedAt = st.LastApply.At.Format(time.RFC3339)
	} else if !st.StartedAt.IsZero() {
		v.AppliedAt = st.StartedAt.Format(time.RFC3339)
	}

	if st.State != StateRunning {
		s.fileConnections(&v)

		return v
	}

	for _, u := range st.Upstreams {
		uv := UpstreamView{Name: u.Name, Type: u.Type, Target: u.Target, State: u.ConnState.String()}
		if u.Err != nil {
			f := Classify(u.Err)
			uv.Error, uv.Failure = u.Err.Error(), &f
		}

		v.Upstreams = append(v.Upstreams, uv)
	}

	for _, f := range st.Forwards {
		v.Forwards = append(v.Forwards, ForwardView(f))
	}

	for _, p := range st.Proxies {
		v.Proxies = append(v.Proxies, ProxyView(p))
	}

	for _, t := range st.Tunnels {
		tv := TunnelView{Listen: t.Name, Upstream: t.Upstream, Target: t.Target, State: t.State.String(), Addr: t.Addr, Held: t.Held}
		if t.Err != nil {
			f := Classify(t.Err)
			tv.Error, tv.Failure = t.Err.Error(), &f
		}

		v.Tunnels = append(v.Tunnels, tv)
	}

	return v
}

// loadFileDefaults reads the config file at path, parsed raw (no Validate)
// and with defaults filled in.
func loadFileDefaults(path string) (*config.Config, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.Wrap(err, "read config")
	}

	raw, err := config.LoadRawBytes(src)
	if err != nil {
		return nil, err
	}

	return config.WithDefaults(raw), nil
}

// fileConnections fills v's listen address and connections from the
// config file. A file that parses but does not validate still lists them,
// so the window is not blank while the error is fixed. It leaves them empty
// when the file does not parse; the status carries that error elsewhere.
func (s *ConfigService) fileConnections(v *StatusView) {
	cfg, err := loadFileDefaults(s.path)
	if err != nil {
		return
	}

	v.FromFile = true
	v.ListenAddr = cfg.Listen

	for _, name := range connNames(cfg) {
		u := cfg.Upstreams[name]
		v.Upstreams = append(v.Upstreams, UpstreamView{Name: name, Type: u.Type, Target: upstreamTarget(u)})
	}

	for _, f := range forwardStatus(cfg) {
		v.Forwards = append(v.Forwards, ForwardView(f))
	}

	for _, p := range proxyStatus(cfg) {
		v.Proxies = append(v.Proxies, ProxyView(p))
	}

	ls := slices.SortedFunc(slices.Values(cfg.Listeners), func(a, b config.Listener) int {
		return strings.Compare(a.Listen, b.Listen)
	})

	for _, l := range ls {
		v.Tunnels = append(v.Tunnels, TunnelView{Listen: l.Listen, Upstream: l.Upstream, Target: l.Target})
	}
}

// decodeDraft decodes the draft's config, rejecting unknown fields.
func decodeDraft(d Draft) (*config.Config, error) {
	dec := json.NewDecoder(bytes.NewReader(d.Config))
	dec.DisallowUnknownFields()

	var cfg config.Config
	if err := dec.Decode(&cfg); err != nil {
		return nil, errors.Wrap(err, "decode draft")
	}

	return &cfg, nil
}

// sameConfig reports whether a and b are equal, treating nil and empty
// slices and maps as equal.
func sameConfig(a, b *config.Config) bool {
	return reflect.DeepEqual(normalize(a), normalize(b))
}

func normalize(c *config.Config) config.Config {
	n := *c

	if len(n.Upstreams) == 0 {
		n.Upstreams = nil
	}

	if len(n.Rules) == 0 {
		n.Rules = nil
	}

	if len(n.Listeners) == 0 {
		n.Listeners = nil
	}

	if n.Chrome != nil && len(n.Chrome.Flags) == 0 {
		ch := *n.Chrome
		ch.Flags = nil
		n.Chrome = &ch
	}

	return n
}

func hashOf(b []byte) string {
	sum := sha256.Sum256(b)

	return hex.EncodeToString(sum[:])
}
