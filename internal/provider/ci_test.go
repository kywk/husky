package provider

import "testing"

func TestDispatchRejection(t *testing.T) {
	for _, tc := range []struct {
		code    DispatchRejection
		valid   bool
		message string
	}{
		{"workflow_filtered", true, "CI 的 workflow 規則阻止建立 pipeline"},
		{"jobs_filtered", true, "CI 規則未留下可執行的 job，無法建立 pipeline"},
		{"unknown", false, "CI 拒絕建立 pipeline"},
	} {
		if tc.code.Valid() != tc.valid || tc.code.Error() != tc.message {
			t.Errorf("unexpected rejection for %q", string(tc.code))
		}
	}
}
