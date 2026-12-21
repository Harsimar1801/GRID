package application

import (
	"encoding/json"
	"grid.local/grid/internal/workload/predefined"
	"strings"
	"testing"
)

func TestTree(t *testing.T) {
	for _, n := range []int{1, 2, 3, 5, 9, 16, 128} {
		for _, fan := range []int{2, 3, 16} {
			plan := Sum{FanIn: fan, JoinAttempts: 1}.Decompose(n, 3)
			if err := plan.Validate(n, 3); err != nil {
				t.Fatal(n, fan, err)
			}
			weights := make([]int, len(plan.Nodes))
			for i, node := range plan.Nodes {
				if i < n {
					weights[i] = 1
					continue
				}
				if node.Attempts != 1 {
					t.Fatal("join policy")
				}
				for _, j := range node.Parents {
					weights[i] += weights[j]
				}
			}
			if weights[len(weights)-1] != n {
				t.Fatal("duplicated source")
			}
		}
	}
	for _, deps := range [][]int32{{0, 0}, {0, 2}, {-1, 0}, {0}, {1, 0}, nil} {
		p := Sum{FanIn: 2}.Decompose(2, 2)
		p.Nodes[2].Parents = deps
		if p.Validate(2, 2) == nil {
			t.Fatal(deps)
		}
	}
	if (Sum{FanIn: 2}).Decompose(129, 2).Validate(129, 2) == nil {
		t.Fatal("oversized")
	}
	if _, err := (Request{Kind: "shell"}).Resolve(); err == nil {
		t.Fatal("unknown kind")
	}
}
func TestExactJoin(t *testing.T) {
	d := Sum{}
	var inputs [][]byte
	for _, s := range []string{"-1.125", "2.375"} {
		raw, err := predefined.Run(t.Context(), d.Operation(), strings.NewReader("value\n"+s+"\n"))
		if err != nil {
			t.Fatal(err)
		}
		inputs = append(inputs, raw)
	}
	in, err := d.Join(inputs)
	if err != nil || in.Expected != "1.25" || string(in.Content) != "value\n-1.125\n2.375\n" {
		t.Fatal(in, err)
	}
	raw, err := in.Seal("key")
	if err != nil || json.Unmarshal(raw, &in) != nil || !in.Valid("key") || in.Valid("other") {
		t.Fatal("seal")
	}
	in.Content[0]++
	if in.Valid("key") {
		t.Fatal("mutation")
	}
	if _, err = d.Join(append(inputs, nil)); err == nil {
		t.Fatal("bad receipt")
	}
}
