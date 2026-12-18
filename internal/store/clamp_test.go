package store

import "testing"

func TestElevationNeverNegative(t *testing.T) {
	s := &Station{SensorHeight: 2.22}
	if got := s.Elevation(2.23); got != 0 {
		t.Fatalf("elevasi minus harus jadi 0, dapat %v", got)
	}
	if got := s.Elevation(-1); got != 2.22 {
		t.Fatalf("jarak minus harus dianggap 0 (elevasi=tinggi sensor), dapat %v", got)
	}
	s.LevelOffset = -0.05
	if got := s.Elevation(1); got < 1.169 || got > 1.171 {
		t.Fatalf("elevasi normal salah: %v", got)
	}
	neg, negD := -0.02, -3.0
	p := Point{Elevation: &neg, Distance: &negD}
	clampPoint(&p)
	if *p.Elevation != 0 || *p.Distance != 0 {
		t.Fatalf("clampPoint gagal: elev=%v dist=%v", *p.Elevation, *p.Distance)
	}
}
