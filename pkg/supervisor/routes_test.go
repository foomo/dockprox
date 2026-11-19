package supervisor_test

import (
	"sync"
	"testing"

	"github.com/foomo/dockprox/pkg/match"
	"github.com/foomo/dockprox/pkg/supervisor"
	"github.com/foomo/dockprox/pkg/upstream"
)

func routesTo(t *testing.T, pattern string, d upstream.Dialer) (*match.Matcher, *upstream.Registry) {
	t.Helper()

	m, err := match.New([]match.Rule{{Pattern: pattern, Upstream: d.Name()}}, map[string]struct{}{d.Name(): {}})
	if err != nil {
		t.Fatal(err)
	}

	return m, upstream.NewRegistryFrom(map[string]upstream.Dialer{d.Name(): d})
}

func TestRoutes(t *testing.T) {
	var r supervisor.Routes

	if got := r.Route("a.test").Name(); got != "direct" {
		t.Fatalf("zero value routes to %q, want direct", got)
	}

	a, b := upstream.NewDirect("a"), upstream.NewDirect("b")

	r.Store(routesTo(t, "*.test", a))

	if got := r.Route("x.test"); got != a {
		t.Fatalf("Route(x.test) = %v, want a", got.Name())
	}

	if got := r.Route("x.other").Name(); got != "direct" {
		t.Fatalf("unmatched host routes to %q, want direct", got)
	}

	r.Store(routesTo(t, "*.test", b))

	if got := r.Route("x.test"); got != b {
		t.Fatalf("after Store, Route(x.test) = %v, want b", got.Name())
	}
}

func TestRoutes_ConcurrentRouteAndStore(t *testing.T) {
	var r supervisor.Routes

	a, b := upstream.NewDirect("a"), upstream.NewDirect("b")
	ma, ra := routesTo(t, "*.test", a)
	mb, rb := routesTo(t, "*.test", b)

	var wg sync.WaitGroup

	for i := range 4 {
		wg.Go(func() {
			for j := range 1000 {
				if (i+j)%2 == 0 {
					r.Store(ma, ra)
				} else {
					r.Store(mb, rb)
				}

				if d := r.Route("x.test"); d != a && d != b && d.Name() != "direct" {
					t.Errorf("Route returned %q", d.Name())
				}
			}
		})
	}

	wg.Wait()
}
