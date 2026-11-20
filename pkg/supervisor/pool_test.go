package supervisor_test

import (
	"context"
	"errors"
	"net"
	"sync"
	"testing"

	"github.com/foomo/dockprox/pkg/config"
	"github.com/foomo/dockprox/pkg/supervisor"
	"github.com/foomo/dockprox/pkg/upstream"
)

// fakeDialer records its via and whether it was closed.
type fakeDialer struct {
	name   string
	via    upstream.Dialer
	closed bool
}

func (f *fakeDialer) Name() string { return f.name }

func (f *fakeDialer) Dial(context.Context, string) (net.Conn, error) {
	return nil, errors.New("fake")
}

func (f *fakeDialer) Close() error {
	f.closed = true
	return nil
}

// fakeBuild counts builds and fails for the upstream named fail.
type fakeBuild struct {
	mu    sync.Mutex
	built []*fakeDialer
	fail  string
}

func (b *fakeBuild) build(name string, _ config.Upstream, via upstream.Dialer) (upstream.Dialer, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if name == b.fail {
		return nil, errors.New("build failed")
	}

	d := &fakeDialer{name: name, via: via}
	b.built = append(b.built, d)

	return d, nil
}

func apply(t *testing.T, p *supervisor.Pool, old, new *config.Config) []upstream.Dialer { //nolint:predeclared // old/new pair
	t.Helper()

	pd, err := p.Prepare(new, supervisor.Diff(old, new))
	if err != nil {
		t.Fatal(err)
	}

	_, released := p.Commit(pd)

	return released
}

func TestPool_KeepReplaceRemove(t *testing.T) {
	b := &fakeBuild{}
	p := supervisor.NewPool(b.build)

	old := baseConfig()
	apply(t, p, nil, old)

	if len(b.built) != 3 {
		t.Fatalf("built %d dialers, want 3", len(b.built))
	}

	keptVPN, _ := p.Get("vpn")
	oldJump, _ := p.Get("jump")
	oldBastion, _ := p.Get("bastion")

	if via := oldBastion.(*fakeDialer).via; via != oldJump { //nolint:forcetypeassert // the fake build returns only *fakeDialer
		t.Fatal("ssh upstream not built with its via dialer")
	}

	// jump changes: jump and bastion (via jump) are replaced, vpn is kept.
	next := baseConfig()
	j := next.Upstreams["jump"]
	j.Addr = "127.0.0.1:1090"
	next.Upstreams["jump"] = j

	released := apply(t, p, old, next)

	if d, _ := p.Get("vpn"); d != keptVPN {
		t.Fatal("kept upstream got a new dialer")
	}

	newJump, _ := p.Get("jump")
	newBastion, _ := p.Get("bastion")

	if via := newBastion.(*fakeDialer).via; newBastion == oldBastion || via != newJump { //nolint:forcetypeassert // the fake build returns only *fakeDialer
		t.Fatal("ssh upstream whose via was replaced did not get a new dialer on the new via")
	}

	if len(released) != 2 || !p.Has("jump", newJump) || p.Has("jump", oldJump) {
		t.Fatalf("released %d dialers, want the old jump and bastion", len(released))
	}

	// Removing vpn releases it.
	last := baseConfig()
	last.Upstreams["jump"] = j
	delete(last.Upstreams, "vpn")

	released = apply(t, p, next, last)
	if len(released) != 1 || released[0] != keptVPN {
		t.Fatalf("released = %v, want the vpn dialer", released)
	}

	if _, ok := p.Get("vpn"); ok {
		t.Fatal("removed upstream still in the pool")
	}
}

func TestPool_PrepareFailureLeavesPoolUnchanged(t *testing.T) {
	b := &fakeBuild{}
	p := supervisor.NewPool(b.build)

	old := baseConfig()
	apply(t, p, nil, old)

	vpn, _ := p.Get("vpn")

	next := baseConfig()
	next.Upstreams["extra"] = config.Upstream{Type: config.UpstreamDirect}
	next.Upstreams["broken"] = config.Upstream{Type: config.UpstreamSSH, Host: "h", KeyFile: "/k"}
	b.fail = "broken"

	if _, err := p.Prepare(next, supervisor.Diff(old, next)); err == nil {
		t.Fatal("Prepare succeeded with a failing build")
	}

	for _, d := range b.built[3:] {
		if !d.closed {
			t.Fatalf("dialer %q built by the failed Prepare was not closed", d.name)
		}
	}

	if d, _ := p.Get("vpn"); d != vpn {
		t.Fatal("pool changed after a failed Prepare")
	}

	if _, ok := p.Get("extra"); ok {
		t.Fatal("dialer from the failed Prepare was installed")
	}
}

func TestPool_ClearAndClose(t *testing.T) {
	b := &fakeBuild{}
	p := supervisor.NewPool(b.build)
	apply(t, p, nil, baseConfig())

	if err := p.Close(); err != nil {
		t.Fatal(err)
	}

	for _, d := range b.built {
		if !d.closed {
			t.Fatalf("Close left %q open", d.name)
		}
	}

	if got := p.Clear(); len(got) != 0 {
		t.Fatalf("Clear after Close returned %d dialers", len(got))
	}
}

func TestPool_Discard(t *testing.T) {
	b := &fakeBuild{}
	p := supervisor.NewPool(b.build)

	cfg := baseConfig()

	pd, err := p.Prepare(cfg, supervisor.Diff(nil, cfg))
	if err != nil {
		t.Fatal(err)
	}

	p.Discard(pd)
	p.Discard(nil)

	for _, d := range b.built {
		if !d.closed {
			t.Fatalf("Discard left %q open", d.name)
		}
	}

	if _, ok := p.Get("vpn"); ok {
		t.Fatal("Discard installed a dialer")
	}
}
