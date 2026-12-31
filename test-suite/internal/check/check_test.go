package check

import (
	"strings"
	"testing"

	"github.com/IBM/ibm-spectrum-scale-csi/test-suite/internal/manifest"
)

func TestExpectExactAndScenarioV3(t *testing.T) {
	ep := &manifest.Endpoint{ResponseFields: []manifest.Field{{Path: "response.id", Type: "integer", Required: true}}}
	ok := []byte(`{"done":true,"metadata":{"status":"DONE"},"response":{"id":5,"max_inodes":"100352"}}`)
	sc := &manifest.Scenario{HTTP: 200, Kind: "success",
		Expect: map[string]any{"done": true, "metadata.status": "DONE", "response.id": 5, "response.max_inodes": "100352"}}
	if f := ScenarioV3(ep, sc, 200, ok); len(f) != 0 {
		t.Fatalf("a correct response failed: %v", f)
	}
	if f := ScenarioV3(ep, sc, 500, ok); len(f) != 1 || !strings.Contains(f[0], "HTTP 500") {
		t.Errorf("a wrong HTTP code must fail: %v", f)
	}
	sc.Expect["response.max_inodes"] = "1"
	sc.Expect["gone"] = "x"
	if f := ScenarioV3(ep, sc, 200, ok); len(f) != 2 {
		t.Errorf("a different value and a missing path must both fail: %v", f)
	}

	failed := []byte(`{"metadata":{"status":"FAILED"},"error":{"httpcode":409,"status":"ALREADY_EXISTS","message":"fileset X already exists"}}`)
	sc = &manifest.Scenario{HTTP: 200, Kind: "async_failed", Match: "already exists", Where: "error.message",
		Expect: map[string]any{"metadata.status": "FAILED", "error.httpcode": 409}}
	if f := ScenarioV3(ep, sc, 200, failed); len(f) != 0 {
		t.Fatalf("a failed operation scenario failed: %v", f)
	}
	sc.Match = "nope"
	if f := ScenarioV3(ep, sc, 200, failed); len(f) != 1 {
		t.Errorf("a message that does not match must fail: %v", f)
	}

	sync := []byte(`{"httpcode":401,"message":"authentication failure","status":"UNAUTHENTICATED"}`)
	sc = &manifest.Scenario{HTTP: 401, Kind: "auth", Match: "authentication failure", Where: "message",
		Expect: map[string]any{"status": "UNAUTHENTICATED", "httpcode": 401}}
	if f := ScenarioV3(ep, sc, 401, sync); len(f) != 0 {
		t.Errorf("a sync error scenario failed: %v", f)
	}
}

func TestGetClusterIdScenarioV3(t *testing.T) {
	ep := &manifest.Endpoint{
		ID:           "scaleapi-cluster.1",
		CSIFunctions: []string{"GetClusterId", "GetClusterSummary"},
		ResponseFields: []manifest.Field{
			{Path: "clusters[0].cluster_id", Type: "string", Required: true, Pattern: `^[0-9]+$`},
			{Path: "clusters[0].cluster_name", Type: "string", Required: true},
		},
	}
	sc := &manifest.Scenario{HTTP: 200, Kind: "success"}

	// Valid response
	validBody := []byte(`{"clusters":[{"cluster_id":"2885086030243911074","cluster_name":"remotespectrumscale.ibm.com"}]}`)
	if f := ScenarioV3(ep, sc, 200, validBody); len(f) != 0 {
		t.Fatalf("valid GetClusterId response failed: %v", f)
	}

	// Missing cluster_id
	missingId := []byte(`{"clusters":[{"cluster_name":"remotespectrumscale.ibm.com"}]}`)
	if f := ScenarioV3(ep, sc, 200, missingId); len(f) == 0 {
		t.Errorf("missing cluster_id must fail")
	}

	// Non-numeric cluster_id
	invalidPattern := []byte(`{"clusters":[{"cluster_id":"not-numeric","cluster_name":"remotespectrumscale.ibm.com"}]}`)
	if f := ScenarioV3(ep, sc, 200, invalidPattern); len(f) == 0 {
		t.Errorf("non-numeric cluster_id must fail pattern check")
	}

	// Wrong HTTP status code
	if f := ScenarioV3(ep, sc, 500, validBody); len(f) == 0 {
		t.Errorf("HTTP 500 must fail")
	}
}

func TestGatewayNodesScenarioV3(t *testing.T) {
	ep := &manifest.Endpoint{
		ID:           "scaleapi-nodes.1",
		CSIFunctions: []string{"GetGatewayNode", "ListGatewayNodes"},
		ResponseFields: []manifest.Field{
			{Path: "clusters[0].nodes", Type: "array", Required: true},
			{Path: "clusters[0].nodes[].admin_node_name", Type: "string", Required: true},
			{Path: "clusters[0].nodes[].node_designations", Type: "array", Required: true},
		},
	}
	sc := &manifest.Scenario{HTTP: 200, Kind: "success"}

	// Valid response with gateway node designation
	validBody := []byte(`{"clusters":[{"nodes":[{"admin_node_name":"worker-1.fyre.ibm.com","node_designations":["quorum","manager","gateway","perfmon"]}]}]}`)
	if f := ScenarioV3(ep, sc, 200, validBody); len(f) != 0 {
		t.Fatalf("valid gateway nodes response failed: %v", f)
	}

	// Missing node_designations
	missingDesig := []byte(`{"clusters":[{"nodes":[{"admin_node_name":"worker-1.fyre.ibm.com"}]}]}`)
	if f := ScenarioV3(ep, sc, 200, missingDesig); len(f) == 0 {
		t.Errorf("missing node_designations must fail")
	}

	// Missing admin_node_name
	missingName := []byte(`{"clusters":[{"nodes":[{"node_designations":["gateway"]}]}]}`)
	if f := ScenarioV3(ep, sc, 200, missingName); len(f) == 0 {
		t.Errorf("missing admin_node_name must fail")
	}
}

func TestFilesystemListScenarioV3(t *testing.T) {
	ep := &manifest.Endpoint{
		ID:           "scaleapi-fs.1",
		API:          "filesystem.list",
		CSIFunctions: []string{"ListFilesystems"},
		ResponseFields: []manifest.Field{
			{Path: "filesystems", Type: "array", Required: true},
			{Path: "filesystems[].name", Type: "string", Required: true},
		},
	}
	sc := &manifest.Scenario{HTTP: 200, Kind: "success"}

	// Valid response
	validBody := []byte(`{"filesystems":[{"name":"fs1","default_mount_point":"/ibm/fs1"},{"name":"fs2","default_mount_point":"/ibm/fs2"}]}`)
	if f := ScenarioV3(ep, sc, 200, validBody); len(f) != 0 {
		t.Fatalf("valid filesystem.list response failed: %v", f)
	}

	// Missing filesystems array
	missingArray := []byte(`{}`)
	if f := ScenarioV3(ep, sc, 200, missingArray); len(f) == 0 {
		t.Errorf("missing filesystems array must fail")
	}

	// Missing name in filesystems item
	missingName := []byte(`{"filesystems":[{"default_mount_point":"/ibm/fs1"}]}`)
	if f := ScenarioV3(ep, sc, 200, missingName); len(f) == 0 {
		t.Errorf("missing filesystems[].name must fail")
	}
}

func TestFilesystemGetScenarioV3(t *testing.T) {
	ep := &manifest.Endpoint{
		ID:           "scaleapi-fs.2",
		API:          "filesystem.get",
		CSIFunctions: []string{"GetFilesystemMountDetails", "IsFilesystemMountedOnGUINode", "GetFilesystemMountpoint", "GetFilesystemDetails", "GetFsUid"},
		ResponseFields: []manifest.Field{
			{Path: "name", Type: "string", Required: true},
			{Path: "uid", Type: "string", Required: true},
			{Path: "default_mount_point", Type: "string", Required: false},
		},
	}
	sc := &manifest.Scenario{HTTP: 200, Kind: "success"}

	// Valid response
	validBody := []byte(`{"name":"fs1","uid":"E2710B0A:6B2156CF","default_mount_point":"/ibm/fs1","block_size":4194304}`)
	if f := ScenarioV3(ep, sc, 200, validBody); len(f) != 0 {
		t.Fatalf("valid filesystem.get response failed: %v", f)
	}

	// Missing uid
	missingUid := []byte(`{"name":"fs1","default_mount_point":"/ibm/fs1"}`)
	if f := ScenarioV3(ep, sc, 200, missingUid); len(f) == 0 {
		t.Errorf("missing uid must fail")
	}

	// Missing name
	missingName := []byte(`{"uid":"E2710B0A:6B2156CF","default_mount_point":"/ibm/fs1"}`)
	if f := ScenarioV3(ep, sc, 200, missingName); len(f) == 0 {
		t.Errorf("missing name must fail")
	}
}

func TestPoolListScenarioV3(t *testing.T) {
	ep := &manifest.Endpoint{
		ID:           "scaleapi-pool.1",
		API:          "pool.list",
		CSIFunctions: []string{"GetFirstDataTier"},
		ResponseFields: []manifest.Field{
			{Path: "storage_pools", Type: "array", Required: true},
			{Path: "storage_pools[].name", Type: "string", Required: true},
		},
	}
	sc := &manifest.Scenario{HTTP: 200, Kind: "success"}

	// Valid response
	validBody := []byte(`{"storage_pools":[{"name":"system","filesystem":"fs1"},{"name":"gold","filesystem":"fs1"}]}`)
	if f := ScenarioV3(ep, sc, 200, validBody); len(f) != 0 {
		t.Fatalf("valid pool.list response failed: %v", f)
	}

	// Missing storage_pools array
	missingArray := []byte(`{}`)
	if f := ScenarioV3(ep, sc, 200, missingArray); len(f) == 0 {
		t.Errorf("missing storage_pools array must fail")
	}

	// Missing name in pool item
	missingName := []byte(`{"storage_pools":[{"filesystem":"fs1"}]}`)
	if f := ScenarioV3(ep, sc, 200, missingName); len(f) == 0 {
		t.Errorf("missing storage_pools[].name must fail")
	}
}

func TestFilesetGetAndListScenarioV3(t *testing.T) {
	epGet := &manifest.Endpoint{
		ID:           "scaleapi-fset.1",
		API:          "fileset.get",
		CSIFunctions: []string{"CheckIfFilesetExist", "GetFileSetResponseFromName", "GetFileSetUid", "ListFileset"},
		ResponseFields: []manifest.Field{
			{Path: "name", Type: "string", Required: true},
			{Path: "fs_name", Type: "string", Required: true},
			{Path: "id", Type: "integer", Required: true},
			{Path: "status", Type: "string", Required: true},
			{Path: "path", Type: "string", Required: true},
		},
	}
	sc := &manifest.Scenario{HTTP: 200, Kind: "success"}

	// Valid fileset.get response (actual live v3 response format)
	validGetBody := []byte(`{"name":"root","fs_name":"fs1","id":0,"status":"FILESETSTATUS_LINKED","path":"/ibm/fs1"}`)
	if f := ScenarioV3(epGet, sc, 200, validGetBody); len(f) != 0 {
		t.Fatalf("valid fileset.get response failed: %v", f)
	}

	// Missing status
	missingStatus := []byte(`{"name":"root","fs_name":"fs1","id":0,"path":"/ibm/fs1"}`)
	if f := ScenarioV3(epGet, sc, 200, missingStatus); len(f) == 0 {
		t.Errorf("missing status must fail")
	}

	epList := &manifest.Endpoint{
		ID:           "scaleapi-fset.4",
		API:          "fileset.list",
		CSIFunctions: []string{"ListCSIIndependentFilesets", "GetFilesetsInodeSpace", "CheckFilesetWithAFMTarget"},
		ResponseFields: []manifest.Field{
			{Path: "response.filesets", Type: "array", Required: true},
			{Path: "response.filesets[].name", Type: "string", Required: true},
			{Path: "response.filesets[].id", Type: "integer", Required: true},
			{Path: "response.filesets[].status", Type: "string", Required: true},
		},
	}

	validListBody := []byte(`{"done":true,"metadata":{"status":"DONE"},"response":{"filesets":[{"name":"root","id":0,"status":"FILESETSTATUS_LINKED"},{"name":"fset1","id":1,"status":"FILESETSTATUS_LINKED"}]}}`)
	if f := ScenarioV3(epList, sc, 200, validListBody); len(f) != 0 {
		t.Fatalf("valid fileset.list response failed: %v", f)
	}
}
