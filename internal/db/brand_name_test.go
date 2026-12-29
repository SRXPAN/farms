package db

import (
	"strings"
	"testing"
)

func TestBrandNameFitsAScreen(t *testing.T) {
	for _, name := range []string{"Моя кухня", "  Кухня  ", "Кухня & Co №1", strings.Repeat("ї", MaxBrandName), "شهر\u200cها"} {
		if err := CheckBrandName(name); err != nil {
			t.Errorf("%q: %v", name, err)
		}
	}
	for _, name := range []string{"", "   ", strings.Repeat("ї", MaxBrandName+1), "Два\nрядки", "Ноль\x00", "\u202eназад", "\xff\xfe"} {
		if CheckBrandName(name) == nil {
			t.Errorf("%q was taken", name)
		}
	}
}
