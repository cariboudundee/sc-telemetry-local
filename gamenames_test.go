package main

import "testing"

func TestGameNames(t *testing.T) {
	g := &gameNames{ready: make(chan struct{})}
	g.m = map[string]string{}
	g.parse([]byte("\xef\xbb\xbfvehicle_NameRSI_Perseus=RSI Perseus\nvehicle_NameRSI_Perseus_short=Perseus\nvehicle_DescRSI_Perseus=long\n" +
		"vehicle_NameGAMA_Hyun,P=Gatac Hyun\nitem_NameTOAG_LaserRepeater_S3=Yeng’tu Repeater\nvehicle_NameXX=<= PLACEHOLDER =>\nother=1\n"))
	close(g.ready)
	if n, s := g.vehicle("RSI_Perseus"); n != "RSI Perseus" || s != "Perseus" {
		t.Errorf("perseus %q %q", n, s)
	}
	if n, _ := g.vehicle("GAMA_Hyun_877720524217"); n != "Gatac Hyun" {
		t.Errorf("hyun %q", n)
	}
	if n := g.item("TOAG_LaserRepeater_S3_877720524317"); n != "Yeng’tu Repeater" {
		t.Errorf("arme %q", n)
	}
	if l := g.ships(); len(l) != 2 || l[0].ID != "GAMA_Hyun" || l[1].Name != "RSI Perseus" {
		t.Errorf("liste %+v", l)
	}
}