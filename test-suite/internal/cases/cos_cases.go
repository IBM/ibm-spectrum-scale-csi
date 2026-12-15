package cases

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/IBM/ibm-spectrum-scale-csi/test-suite/internal/runner"
)

const cosOff = "the AFM/COS test is off (it creates an export map, bucket keys and a cache fileset against a real object store); " +
	"enable it with --cos-test, TS_COS_TEST=1 or cos.enabled in the input file"

const cacheTmpDir = ".cachevolumetmp" // CacheTempDirName in the driver

// cosReady returns a skip reason when the opt-in test cannot run, or "".
func cosReady(e *runner.Env) string {
	k := e.COS
	switch {
	case !k.Enabled:
		return cosOff
	case k.Endpoint == "" || k.Bucket == "":
		return "COS test enabled but cos.endpoint or cos.bucket is missing from the input file"
	case k.AccessKey == "" || k.SecretKey == "":
		return "COS test enabled but no access key / secret key: set cos.access_key and cos.secret_key, or TS_COS_ACCESS_KEY and TS_COS_SECRET_KEY"
	}
	if _, err := cosEndpoint(e); err != nil {
		return err.Error()
	}
	if cosGateway(e) == "" {
		return "COS test enabled but no gateway node: set cos.gateway_node, or give the cluster a node with roles.gatewayNode"
	}
	return ""
}

func cosGateway(e *runner.Env) string {
	if e.COS.GatewayNode != "" {
		return e.COS.GatewayNode
	}
	return str(e, "gatewayNode")
}

func cosEndpoint(e *runner.Env) (*url.URL, error) {
	u, err := url.Parse(e.COS.Endpoint)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, fmt.Errorf("cos.endpoint %q must be a URL like https://s3.example.com:443", e.COS.Endpoint)
	}
	return u, nil
}

func cosMap(e *runner.Env) string  { return fsetName(e) + "-cos-exportmap" }
func cosFset(e *runner.Env) string { return fsetName(e) + "-cos" }

// cosKeyID is how the driver names the bucket keys it deletes: <bucket>:<export map>.
func cosKeyID(e *runner.Env) string { return e.COS.Bucket + ":" + cosMap(e) }

func cosRun(id string, f func(ctx context.Context, e *runner.Env) error) runner.Case {
	return c(id, func(ctx context.Context, e *runner.Env) error {
		if why := cosReady(e); why != "" {
			return runner.Skipf("%s", why)
		}
		return f(ctx, e)
	})
}

// cosCases follow the driver's order: export map, bucket keys, cache fileset; then undo in reverse.
// Everything is named csits-<RunID>-cos* and removed again, also after a failure.
func cosCases() []runner.Case {
	return []runner.Case{
		cosRun("afm_mapping.create.ok", func(ctx context.Context, e *runner.Env) error {
			u, _ := cosEndpoint(e)
			body := map[string]any{
				"mapName":            cosMap(e),
				"exportMap":          []string{u.Hostname() + "/" + cosGateway(e)},
				"noServerResolution": true,
			}
			e.State["cosMapMade"] = true
			_, err := asyncStep(ctx, e, "afm_mapping.create", "ok", "job_completed",
				req{method: http.MethodPost, path: "/nodes/afm/mapping", body: body})
			return err
		}),
		cosRun("bucket_keys.set.ok", func(ctx context.Context, e *runner.Env) error {
			if !boolState(e, "cosMapMade") {
				return runner.Skipf("afm_mapping.create.ok did not run")
			}
			body := map[string]any{
				"bucket": e.COS.Bucket, "accessKey": e.COS.AccessKey, "secretKey": e.COS.SecretKey, "server": cosMap(e),
			}
			e.State["cosKeysSet"] = true
			_, err := asyncStep(ctx, e, "bucket_keys.set", "ok", "job_completed",
				req{method: http.MethodPut, path: "/bucket/keys", body: body})
			return err
		}),
		cosRun("fileset.create_cos.ok", func(ctx context.Context, e *runner.Env) error {
			if !boolState(e, "cosKeysSet") {
				return runner.Skipf("bucket_keys.set.ok did not run")
			}
			u, _ := cosEndpoint(e)
			port := u.Port()
			if port == "" {
				port = "443" // defaultS3Port in the driver
			}
			// The driver points the fileset at the export map name, not at the S3 host.
			body := map[string]any{
				"filesetName": cosFset(e), "mode": e.COS.Mode, "useObjectFs": true, "bucket": e.COS.Bucket,
				"endpoint": u.Scheme + "://" + cosMap(e) + ":" + port, "verifyKeys": true, "makeActive": true,
				"tmpDir": cacheTmpDir,
			}
			if u.Scheme == "https" {
				body["useSslCertVerify"] = true
			}
			e.State["cosFsetMade"] = true
			_, err := asyncStep(ctx, e, "fileset.create_cos", "ok", "job_completed",
				req{method: http.MethodPost, path: fsBase(e) + "/filesets/cos", body: body})
			return err
		}),

		// Undo in reverse. The fileset goes first: it depends on the keys and the map.
		cosRun("cos.cleanup_fileset", func(ctx context.Context, e *runner.Env) error {
			if !boolState(e, "cosFsetMade") {
				return runner.Skipf("no cache fileset was created")
			}
			// An AFM cache fileset must be unlinked before delete; an error here only means it is not linked.
			_ = rawJob(ctx, e, http.MethodDelete, fsetPath(e, cosFset(e))+"/link", nil)
			if err := rawJob(ctx, e, http.MethodDelete, fsetPath(e, cosFset(e))+"?force_unlink=false", nil); err != nil {
				return fmt.Errorf("could not delete the cache fileset %s: %w", cosFset(e), err)
			}
			e.State["cosFsetMade"] = false
			return nil
		}),
		cosRun("bucket_keys.delete.ok", func(ctx context.Context, e *runner.Env) error {
			if !boolState(e, "cosKeysSet") {
				return runner.Skipf("bucket_keys.set.ok did not run")
			}
			_, err := asyncStep(ctx, e, "bucket_keys.delete", "ok", "job_completed",
				req{method: http.MethodDelete, path: "/bucket/keys/" + cosKeyID(e)})
			if err == nil {
				e.State["cosKeysSet"] = false
			}
			return err
		}),
		cosRun("afm_mapping.delete.ok", func(ctx context.Context, e *runner.Env) error {
			if !boolState(e, "cosMapMade") {
				return runner.Skipf("afm_mapping.create.ok did not run")
			}
			_, err := asyncStep(ctx, e, "afm_mapping.delete", "ok", "job_completed",
				req{method: http.MethodDelete, path: "/nodes/afm/mapping/" + cosMap(e)})
			if err == nil {
				e.State["cosMapMade"] = false
			}
			return err
		}),
		// Last resort: anything an earlier case left behind (it failed before its own cleanup case).
		cosRun("cos.cleanup_leftovers", func(ctx context.Context, e *runner.Env) error {
			var left []string
			if boolState(e, "cosFsetMade") {
				_ = rawJob(ctx, e, http.MethodDelete, fsetPath(e, cosFset(e))+"/link", nil)
				if err := rawJob(ctx, e, http.MethodDelete, fsetPath(e, cosFset(e))+"?force_unlink=false", nil); err != nil {
					left = append(left, "fileset "+cosFset(e))
				}
			}
			if boolState(e, "cosKeysSet") {
				if err := rawJob(ctx, e, http.MethodDelete, "/bucket/keys/"+cosKeyID(e), nil); err != nil {
					left = append(left, "bucket keys "+cosKeyID(e))
				}
			}
			if boolState(e, "cosMapMade") {
				if err := rawJob(ctx, e, http.MethodDelete, "/nodes/afm/mapping/"+cosMap(e), nil); err != nil {
					left = append(left, "export map "+cosMap(e))
				}
			}
			if len(left) > 0 {
				return fmt.Errorf("could not remove: %v; delete them by hand", left)
			}
			return nil
		}),
	}
}

func boolState(e *runner.Env, key string) bool { b, _ := e.State[key].(bool); return b }
