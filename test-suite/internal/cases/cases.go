// Package cases holds the test cases the runner executes.
//
// Every case calls the live GUI, then checks the response against the manifest scenario of the same name.
// Only the fields the CSI driver reads are checked (see manifest/endpoints.yaml).
package cases

import (
	"bytes"
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/IBM/ibm-spectrum-scale-csi/test-suite/internal/check"
	"github.com/IBM/ibm-spectrum-scale-csi/test-suite/internal/runner"
)

// CapAuthNegative enables the wrong-password (401) cases. Repeated bad logins can lock the GUI user,
// so only cluster.get.unauthorized runs by default.
const CapAuthNegative = "auth_negative"

// All returns every case in execution order. The wrong-password (401) cases come last, so they
// show up together at the end of the console output, --list-cases and the reports.
func All() []runner.Case {
	var cs []runner.Case
	cs = append(cs, clusterCases()...)
	cs = append(cs, nodeCases()...)
	cs = append(cs, filesystemCases()...)
	cs = append(cs, poolCases()...)
	cs = append(cs, filesetCases()...)
	cs = append(cs, teardownCases()...)
	cs = append(cs, cosCases()...)   // opt-in; skipped unless the user asks for it
	cs = append(cs, mountCases()...) // opt-in; skipped unless the user asks for it
	return unauthorizedLast(cs)
}

// unauthorizedLast keeps the order of the cases but moves every *unauthorized case to the end.
// They need no state from other cases, and they create nothing, so running them last is safe.
func unauthorizedLast(cs []runner.Case) []runner.Case {
	out := make([]runner.Case, 0, len(cs))
	var bad []runner.Case
	for _, c := range cs {
		if strings.HasSuffix(c.ID, "unauthorized") {
			bad = append(bad, c)
			continue
		}
		out = append(out, c)
	}
	return append(out, bad...)
}

// mk builds a mkReq from a function that returns path and body.
func mk(method string, f func(e *runner.Env) (string, any, error)) mkReq {
	return func(e *runner.Env) (req, error) {
		p, b, err := f(e)
		if err != nil {
			return req{}, err
		}
		return req{method: method, path: p, body: b}, nil
	}
}

func get(path string) mkReq {
	return mk("GET", func(*runner.Env) (string, any, error) { return path, nil, nil })
}

func getf(f func(e *runner.Env) string) mkReq {
	return mk("GET", func(e *runner.Env) (string, any, error) { return f(e), nil, nil })
}

// unauth is the wrong-password case of an endpoint. Only cluster.get runs it without the opt-in capability.
func unauth(endpointID, scenario string, mkr mkReq, optIn bool) runner.Case {
	cs := simple(endpointID, scenario, bad(mkr))
	if optIn {
		cs.Requires = []string{CapAuthNegative}
	}
	return cs
}

func clusterCases() []runner.Case {
	return []runner.Case{
		capture("cluster.get", "ok", get("/cluster"), func(e *runner.Env, b []byte) {
			if v, ok := val(b, "cluster.clusterSummary.clusterId"); ok {
				e.State["clusterId"] = fmt.Sprint(v)
			}
		}),
		unauth("cluster.get", "unauthorized", get("/cluster"), false),

		simple("config.get", "ok", get("/config")),
		unauth("config.get", "unauthorized", get("/config"), true),

		capture("info.get", "ok", get("/info"), func(e *runner.Env, b []byte) {
			// CSI decides snapshot-copy support from this route being present (Info.Paths.SnapCopyOp).
			if v, ok := val(b, "info.serverVersion"); ok {
				e.State["serverVersion"] = fmt.Sprint(v)
			}
			e.State["snapCopy"] = bytes.Contains(b, []byte(`"/filesystems/{filesystemName}/filesets/{filesetName}/snapshotCopy/{snapshotName}"`))
			e.Logf("snapshotCopy route served by this GUI: %v", e.State["snapCopy"])
		}),
		unauth("info.get", "unauthorized", get("/info"), true),
	}
}

func nodeCases() []runner.Case {
	nodes := get("/nodes?fields=roles.gatewayNode")
	health := func(scenario, query string) runner.Case {
		return simple("node.health_states", scenario, mk("GET", func(e *runner.Env) (string, any, error) {
			n, err := need(e, "node")
			if err != nil {
				return "", nil, err
			}
			return "/nodes/" + url.PathEscape(n) + "/health/states" + query, nil, nil
		}))
	}
	return []runner.Case{
		// One case, two scenarios: which one applies depends on whether the cluster has a gateway node.
		c("nodes.list_gateway.ok", func(ctx context.Context, e *runner.Env) error {
			code, body, err := send(ctx, e, req{method: "GET", path: "/nodes?fields=roles.gatewayNode"})
			if err != nil {
				return err
			}
			root, derr := check.Decode(body)
			scenario := "no_gateway"
			if derr == nil {
				if names, st := check.Resolve(root, "nodes[].adminNodeName"); st == check.Found && len(names) > 0 {
					e.State["node"] = fmt.Sprint(names[0])
				}
				if all, st := check.Resolve(root, "nodes[]"); st == check.Found {
					for _, n := range all {
						m, _ := n.(map[string]any)
						roles, _ := m["roles"].(map[string]any)
						if roles["gatewayNode"] == true {
							scenario = "one_gateway"
							if _, set := e.State["gatewayNode"]; !set {
								e.State["gatewayNode"] = fmt.Sprint(m["adminNodeName"])
							}
						}
					}
				}
			}
			e.Logf("gateway nodes present: %v -> scenario %s", scenario == "one_gateway", scenario)
			return verify(e, "nodes.list_gateway", scenario, code, body)
		}),
		unauth("nodes.list_gateway", "unauthorized", nodes, true),

		// ok_system / ok_user depend on the type of the class (--nodeclass, default gatewayNodes).
		c("nodeclass.get.ok", func(ctx context.Context, e *runner.Env) error {
			if e.NodeClass == "" {
				return runner.Skipf("no --nodeclass given")
			}
			code, body, err := send(ctx, e, req{method: "GET", path: "/nodeclasses/" + url.PathEscape(e.NodeClass)})
			if err != nil {
				return err
			}
			scenario := "ok_user"
			if v, ok := val(body, "nodeclasses[0].type"); ok && v == "SYSTEM" {
				scenario = "ok_system"
			}
			return verify(e, "nodeclass.get", scenario, code, body)
		}),
		simple("nodeclass.get", "not_found", getf(func(e *runner.Env) string { return "/nodeclasses/" + nosuch(e) })),
		unauth("nodeclass.get", "unauthorized", get("/nodeclasses/gatewayNodes"), true),

		health("unfiltered", ""),
		health("empty", "?filter=state=HEALTHY,entityType=NODE,component=NOSUCHCOMPONENT"),
		health("csi_filter_gpfs", "?filter=state=HEALTHY,entityType=NODE,component=GPFS"),
		health("state_healthy_only", "?filter=state=HEALTHY"),
		health("component_gpfs_only", "?filter=component=GPFS"),
		simple("node.health_states", "not_found", getf(func(e *runner.Env) string { return "/nodes/" + nosuch(e) + "/health/states" })),
		unauth("node.health_states", "unauthorized", getf(func(e *runner.Env) string { return "/nodes/x/health/states" }), true),
	}
}

func filesystemCases() []runner.Case {
	byName := getf(func(e *runner.Env) string { return fsBase(e) })
	byUUID := func(filter string) mkReq {
		return mk("GET", func(e *runner.Env) (string, any, error) {
			if filter != "" {
				return "/filesystems?filter=" + filter, nil, nil
			}
			u, err := need(e, "fsUUID")
			if err != nil {
				return "", nil, err
			}
			return "/filesystems?filter=uuid=" + u, nil, nil
		})
	}
	return []runner.Case{
		simple("filesystem.list", "ok", get("/filesystems")),
		unauth("filesystem.list", "unauthorized", get("/filesystems"), true),

		capture("filesystem.get", "ok", byName, func(e *runner.Env, b []byte) {
			if v, ok := val(b, "filesystems[0].uuid"); ok {
				e.State["fsUUID"] = fmt.Sprint(v)
			}
			if v, ok := val(b, "filesystems[0].mount.mountPoint"); ok {
				e.State["mount"] = fmt.Sprint(v)
			}
			if v, ok := val(b, "filesystems[0].quota.quotasEnforced"); ok {
				e.State["quotaOn"] = fmt.Sprint(v) != "none"
				e.Logf("quotasEnforced=%v", v)
			}
		}),
		simple("filesystem.get", "not_found", getf(func(e *runner.Env) string { return "/filesystems/" + nosuch(e) })),
		unauth("filesystem.get", "unauthorized", byName, true),

		simple("filesystem.get_by_uuid", "match", byUUID("")),
		simple("filesystem.get_by_uuid", "no_match", byUUID("uuid=00000000:00000000")),
		simple("filesystem.get_by_uuid", "bad_value", byUUID("uuid=")),
		simple("filesystem.get_by_uuid", "bad_filter", byUUID("nosuchfield=1")),
		unauth("filesystem.get_by_uuid", "unauthorized", get("/filesystems?filter=uuid=00000000:00000000"), true),

		// Finding F5: the route the driver calls is not served; the GUI serves .../policies/partition/{name}.
		// This case passes while the GUI keeps answering 404 for it, and fails if that changes.
		simple("filesystem.policy_partition.get", "route_not_served", getf(func(e *runner.Env) string {
			return fsBase(e) + "/partition/csi-defaultRule"
		})),
		simple("filesystem.policy_partition.get", "alt_absent", getf(func(e *runner.Env) string {
			return fsBase(e) + "/policies/partition/" + nosuch(e)
		})),
		unauth("filesystem.policy_partition.get", "alt_unauthorized", getf(func(e *runner.Env) string {
			return fsBase(e) + "/policies/partition/x"
		}), true),

		skipCase("filesystem.set_policy.ok", "skipped for now: it installs a placement-policy partition on the filesystem"),
	}
}

func poolCases() []runner.Case {
	list := getf(func(e *runner.Env) string { return fsBase(e) + "/pools" })
	return []runner.Case{
		capture("pool.list", "ok", list, func(e *runner.Env, b []byte) {
			if v, ok := val(b, "storagePool[0].storagePoolName"); ok {
				e.State["pool"] = fmt.Sprint(v)
			}
		}),
		simple("pool.list", "fs_not_found", get("/filesystems/csits-nosuch/pools")),
		unauth("pool.list", "unauthorized", list, true),

		simple("pool.get", "ok", mk("GET", func(e *runner.Env) (string, any, error) {
			p, err := need(e, "pool")
			return fsBase(e) + "/pools/" + url.PathEscape(p), nil, err
		})),
		simple("pool.get", "not_found", getf(func(e *runner.Env) string { return fsBase(e) + "/pools/" + nosuch(e) })),
		simple("pool.get", "fs_not_found", get("/filesystems/csits-nosuch/pools/system")),
		unauth("pool.get", "unauthorized", getf(func(e *runner.Env) string { return fsBase(e) + "/pools/system" }), true),
	}
}

// skipCase registers an endpoint the suite deliberately does not exercise, so the report shows the gap.
func skipCase(id, why string) runner.Case {
	return c(id, func(context.Context, *runner.Env) error { return runner.Skipf("%s", why) })
}

// when wraps a case so that it skips unless cond returns "" (otherwise the returned text is the skip reason).
func when(cs runner.Case, cond func(e *runner.Env) string) runner.Case {
	run := cs.Run
	cs.Run = func(ctx context.Context, e *runner.Env) error {
		if why := cond(e); why != "" {
			return runner.Skipf("%s", why)
		}
		return run(ctx, e)
	}
	return cs
}

func needQuota(e *runner.Env) string {
	if on, _ := e.State["quotaOn"].(bool); !on {
		return "quotas are not enforced on this filesystem"
	}
	return ""
}

func needSnapCopy(e *runner.Env) string {
	if why := needMount(e); why != "" {
		return why
	}
	if on, _ := e.State["snapCopy"].(bool); !on {
		return "this GUI does not serve the snapshotCopy route"
	}
	return ""
}
