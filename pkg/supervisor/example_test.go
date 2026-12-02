package supervisor_test

import (
	"fmt"

	"github.com/foomo/dockprox/pkg/config"
	"github.com/foomo/dockprox/pkg/supervisor"
)

func ExampleDiff() {
	old := &config.Config{
		Listen: "127.0.0.1:8888",
		Upstreams: map[string]config.Upstream{
			"vpn": {Type: config.UpstreamHTTP, URL: "http://127.0.0.1:3128"},
		},
		Rules: []config.Rule{{Match: "*.corp.test", Upstream: "vpn"}},
	}

	next := &config.Config{
		Listen: "127.0.0.1:8888",
		Upstreams: map[string]config.Upstream{
			"vpn": {Type: config.UpstreamHTTP, URL: "http://127.0.0.1:3129"},
		},
		Rules: []config.Rule{
			{Match: "*.corp.test", Upstream: "vpn"},
			{Match: "*.lab.test", Upstream: "vpn"},
		},
	}

	fmt.Println(supervisor.Diff(old, old).Empty())
	fmt.Println(supervisor.Diff(old, next).Summary())
	// Output:
	// true
	// rules changed, upstream vpn replaced
}
