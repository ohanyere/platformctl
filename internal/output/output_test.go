package output

import (
	"bytes"
	"strings"
	"testing"

	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestDatabaseOwnerLabels(t *testing.T) {
	obj := u.Unstructured{}
	obj.SetLabels(map[string]string{"platform.ohanyere.cv/owner-type": "agent", "platform.ohanyere.cv/owner-id": "worker"})
	var out bytes.Buffer
	if err := Print(&out, "table", false, obj); err != nil || !strings.Contains(out.String(), "agent/worker") {
		t.Fatal("missing label owner", err)
	}
}

func TestSingleObjectCount(t *testing.T) {
	for _, items := range [][]u.Unstructured{nil, {{}, {}}} {
		if err := Print(&bytes.Buffer{}, "json", false, items...); err == nil {
			t.Fatal("expected one object")
		}
	}
}
