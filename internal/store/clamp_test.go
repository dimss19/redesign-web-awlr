package store

import "testing"

func TestElevationSign(t *testing.T) {
	s := &Station{SensorHeight: 2.22}
	if got := s.Elevation(2.32); got > -0.099 || got < -0.101 {
		t.Fatalf("air di bawah titik nol harus minus (-0,10), dapat %v", got)
	}
	if got := s.Elevation(-1); got != 2.22 {
		t.Fatalf("jarak minus harus dianggap 0 (elevasi=tinggi sensor), dapat %v", got)
	}
	s.LevelOffset = -0.05
	if got := s.Elevation(1); got < 1.169 || got > 1.171 {
		t.Fatalf("koreksi minus salah: %v", got)
	}
	s.LevelOffset = 0.30
	if got := s.Elevation(2.42); got < 0.099 || got > 0.101 {
		t.Fatalf("koreksi plus salah: %v", got)
	}
	neg, negD := -0.02, -3.0
	p := Point{Elevation: &neg, Distance: &negD}
	clampPoint(&p)
	if *p.Elevation != -0.02 || *p.Distance != 0 {
		t.Fatalf("clampPoint: elevasi harus tetap minus, jarak jadi 0: elev=%v dist=%v", *p.Elevation, *p.Distance)
	}
}
