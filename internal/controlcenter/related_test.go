package controlcenter

import (
	"fmt"
	"slices"
	"testing"
)

func TestRelatedServicesScopeAndPrecedence(t *testing.T) {
	active := branchRecord{branchIdentity: branchIdentity{"1", "PAY-1", "new"}, active: true}
	old := branchRecord{branchIdentity: branchIdentity{"2", "PAY-1", "old"}, archived: true}
	other := branchRecord{branchIdentity: branchIdentity{"3", "PAY-10", "other"}, active: true}
	m := matrix{
		boards:   []boardTopology{{Service: Service{BoardID: "b"}}, {Service: Service{BoardID: "a"}}},
		branches: map[string][]branchRecord{"a": {old, active, other}, "b": {old}},
	}
	released := map[releasedBranch]bool{{"a", "PAY-1", "old"}: true, {"b", "PAY-1", "old"}: true}
	want := []RelatedService{
		{BoardID: "a", TicketKey: "PAY-1", State: relatedNotDeployed},
		{BoardID: "b", TicketKey: "PAY-1", State: relatedDeployed, HighestEnvironment: "PROD"},
	}
	if got := m.relatedServices([]string{"PAY-1", "PAY-1"}, released); !slices.Equal(got, want) {
		t.Fatalf("related services = %+v, want %+v", got, want)
	}
	if got := m.relatedServices(nil, released); got == nil || len(got) != 0 {
		t.Fatalf("empty batch = %#v", got)
	}
}

func BenchmarkRelatedServices(b *testing.B) {
	records := make([]branchRecord, 10000)
	for i := range records {
		key := fmt.Sprintf("PAY-%05d", i)
		records[i] = branchRecord{branchIdentity: branchIdentity{key, key, key}, active: true}
	}
	m := matrix{boards: []boardTopology{{Service: Service{BoardID: "a"}}}, branches: map[string][]branchRecord{"a": records}}
	for _, size := range []int{1, 100, 1000} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			keys := make([]string, size)
			for i := range keys {
				keys[i] = records[i].ticketKey
			}
			for b.Loop() {
				if len(m.relatedServices(keys, nil)) != size {
					b.Fatal("unexpected service count")
				}
			}
		})
	}
}

func TestRelatedServicesIncludesEvidenceWithoutCards(t *testing.T) {
	selected := branchIdentity{"1", "PAY-1", "one"}
	other := branchIdentity{"2", "PAY-2", "two"}
	m := matrix{
		boards: []boardTopology{{Service: Service{BoardID: "a"}}},
		targets: map[string][]*deploymentTarget{"a": {{
			Target:  Target{Current: &Version{}},
			Column:  Column{Role: "SIT", Label: "SIT"},
			members: versionMembers{complete: true, branches: []branchIdentity{selected, other}},
		}, {
			Target: Target{LastSuccessful: &Version{}},
			last:   versionMembers{branches: []branchIdentity{other}},
		}}},
	}
	got := m.relatedServices([]string{"PAY-1"}, nil)
	if len(got) != 1 || got[0].TicketKey != "PAY-1" || got[0].HighestEnvironment != "SIT" {
		t.Fatalf("unexpected target membership: %+v", got)
	}
}
