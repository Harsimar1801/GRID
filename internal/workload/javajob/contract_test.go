package javajob

import (
	"strings"
	"testing"
)

func TestJavaApproval(t *testing.T) {
	hash := strings.Repeat("a", 64)
	a := Approval{Worker: "approved", Package: hash, Image: "sha256:" + hash, Version: "17.0.18", MainClass: "pkg.Main",
		CPU: 50, RAM: 256, Heap: 96, BuildSeconds: 30, RunSeconds: 15}
	p, err := Parse(a.Bytes())
	if err != nil || p.ID() != a.ID() {
		t.Fatal(p, err)
	}
	for _, alter := range []func(*Approval){
		func(x *Approval) { x.MainClass = "-jar" },
		func(x *Approval) { x.MainClass = "pkg/Main" },
		func(x *Approval) { x.Heap = 129 },
		func(x *Approval) { x.RunSeconds = 0 },
		func(x *Approval) { x.Image = "latest" },
		func(x *Approval) { x.Version = "17 *" },
	} {
		x := a
		alter(&x)
		if _, err = Parse(x.Bytes()); err == nil {
			t.Fatal("accepted invalid approval", x)
		}
	}
	a.MainClass = "pkg.Other"
	if a.ID() == p.ID() {
		t.Fatal("main class not bound to invocation")
	}
}
