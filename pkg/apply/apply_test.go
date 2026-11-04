/*
 Licensed under the Apache License, Version 2.0 (the "License");
 you may not use this file except in compliance with the License.
 You may obtain a copy of the License at

     https://www.apache.org/licenses/LICENSE-2.0

 Unless required by applicable law or agreed to in writing, software
 distributed under the License is distributed on an "AS IS" BASIS,
 WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 See the License for the specific language governing permissions and
 limitations under the License.
*/

package apply

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	k8sruntime "k8s.io/apimachinery/pkg/runtime"
)

// TestCRDMatchesOperator checks that crd.yaml is identical to the CRD of the
// armada-operator version in go.mod, which is the primary copy.
func TestCRDMatchesOperator(t *testing.T) {
	goBin, err := exec.LookPath("go")
	if err != nil {
		goBin = filepath.Join(runtime.GOROOT(), "bin", "go")
	}
	out, err := exec.Command(goBin, "list", "-m", "-f", "{{.Dir}}", "opendev.org/airship/armada-operator").Output()
	if err != nil {
		t.Fatalf("locating the armada-operator module: %v", err)
	}
	operatorDir := strings.TrimSpace(string(out))

	want, err := os.ReadFile(filepath.Join(operatorDir, "config", "crd", "bases", "armada.airshipit.org_armadacharts.yaml"))
	if err != nil {
		t.Fatalf("reading the armada-operator CRD: %v", err)
	}
	got, err := os.ReadFile(filepath.Join("..", "..", "crd.yaml"))
	if err != nil {
		t.Fatalf("reading crd.yaml: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("crd.yaml differs from %s; copy the armada-operator CRD into crd.yaml",
			filepath.Join(operatorDir, "config", "crd", "bases", "armada.airshipit.org_armadacharts.yaml"))
	}
}

// TestParsePostRenderers checks that post_renderers and the release options
// of an armada/Chart/v1 document reach the ArmadaChart sent to Kubernetes,
// including explicit false and 0, which the CRD would otherwise default.
func TestParsePostRenderers(t *testing.T) {
	c := &RunCommand{Manifests: filepath.Join("testdata", "post-renderers.yaml")}
	if err := c.ParseManifests(); err != nil {
		t.Fatalf("ParseManifests: %v", err)
	}
	ac := c.ConvertChart(c.airCharts["keystone"])

	if ac.Name != "example-keystone" {
		t.Errorf("name = %q, want example-keystone", ac.Name)
	}
	spec := ac.Spec
	if spec.GetPostRenderStrategy() != "separate" {
		t.Errorf("post_render_strategy = %q, want separate", spec.GetPostRenderStrategy())
	}
	if len(spec.PostRenderers) != 1 || spec.PostRenderers[0].Kustomize == nil ||
		len(spec.PostRenderers[0].Kustomize.Patches) != 2 {
		t.Fatalf("unexpected post_renderers: %+v", spec.PostRenderers)
	}
	target := spec.PostRenderers[0].Kustomize.Patches[0].Target
	if target == nil || target.Kind != "Deployment" || target.LabelSelector != "application=keystone,component=api" {
		t.Errorf("unexpected target: %+v", target)
	}
	if !strings.Contains(spec.PostRenderers[0].Kustomize.Patches[1].Patch, "op: replace") {
		t.Errorf("unexpected JSON6902 patch: %q", spec.PostRenderers[0].Kustomize.Patches[1].Patch)
	}
	if !spec.TakeOwnership || spec.ReleaseLabels["site"] != "example" {
		t.Errorf("release options not parsed: %+v", spec)
	}
	if len(spec.Upgrade.PreUpgrade.Delete) != 1 {
		t.Errorf("existing upgrade.pre.delete lost: %+v", spec.Upgrade.PreUpgrade)
	}

	// InstallChart sends the object through this conversion.
	obj, err := k8sruntime.DefaultUnstructuredConverter.ToUnstructured(ac)
	if err != nil {
		t.Fatalf("ToUnstructured: %v", err)
	}
	data := obj["data"].(map[string]interface{})
	for _, field := range []string{"force_conflicts", "server_side_apply"} {
		if v, ok := data[field]; !ok || v != false {
			t.Errorf("%s = %v (present %v), want an explicit false", field, v, ok)
		}
	}
	upgrade := data["upgrade"].(map[string]interface{})
	if v, ok := upgrade["max_history"]; !ok || v != int64(0) {
		t.Errorf("upgrade.max_history = %v (present %v), want an explicit 0", v, ok)
	}
}
