package eta

import "testing"

func TestProjectCapacity(t *testing.T) {
	s := trace(2)
	s.Jobs[0].ProjectSHA256 = "project-a"
	s.Workers[0].ProjectSHA256 = "project-b"
	if n := s.Predict()[0].EligibleSlots; n != 0 {
		t.Fatal("mismatched capacity", n)
	}
	s.Workers = append(s.Workers, trained("new", 2))
	s.Workers[1].ProjectSHA256 = "project-a"
	if n := s.Predict()[0].EligibleSlots; n != 1 {
		t.Fatal("approved capacity", n)
	}
	s.Jobs[0].ProjectSHA256 = ""
	if n := s.Predict()[0].EligibleSlots; n != 2 {
		t.Fatal("dataset capacity", n)
	}
}
