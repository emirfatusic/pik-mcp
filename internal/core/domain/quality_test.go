package domain

import (
	"strings"
	"testing"
)

func carDetailWithKM(km float64, desc string) ListingDetail {
	d := ListingDetail{ID: 76919426, CategoryID: 18, Price: 9000,
		Attributes: []Attribute{{Code: "kilometra-a", Type: "number", Value: km}}}
	d.Additional.Description = desc
	return d
}

func flagCodes(doc *DetailDoc) []string {
	var out []string
	for _, f := range doc.Flags {
		out = append(out, f.Code)
	}
	return out
}

func TestKMMismatchFlag(t *testing.T) {
	doc := NewDetailDoc(carDetailWithKM(310000, "Redovno servisiran. Mali servis urađen na 315.000 km dana 07.07.2026."))
	if len(doc.Flags) != 1 || doc.Flags[0].Code != "km_mismatch" {
		t.Fatalf("flags = %+v", doc.Flags)
	}
	if !strings.Contains(doc.Flags[0].Message, "315.000") || !strings.Contains(doc.Flags[0].Message, "310.000") {
		t.Fatalf("message must name both figures: %q", doc.Flags[0].Message)
	}
	for _, desc := range []string{"servis na 315000km", "servis na 315 000 km", "315k km na satu"} {
		if codes := flagCodes(NewDetailDoc(carDetailWithKM(310000, desc))); len(codes) != 1 {
			t.Errorf("%q: flags = %v", desc, codes)
		}
	}
}

func TestKMMismatchNoFalsePositive(t *testing.T) {
	for _, desc := range []string{
		"Auto ima 177.500 km, 50 km od Tuzle, motor 2.0 TDI 110 kW.",
		"Prešao 175000km, servis na 170.000 km.",
		"Cijena 25.500 KM, zamjena moguća.",
		"sljedeća zamjena na 240.000 km",
		"Garancija na motor do 200.000 km",
		"",
	} {
		if codes := flagCodes(NewDetailDoc(carDetailWithKM(177500, desc))); len(codes) != 0 {
			t.Errorf("%q: unexpected flags %v", desc, codes)
		}
	}
}

func scoutDetail(model, title, body string) ListingDetail {
	return ListingDetail{ID: 79961200, CategoryID: 18, Price: 30000, Title: title,
		Model:      Ref{ID: 7910, Name: model},
		Attributes: []Attribute{{Code: "tip", Type: "enum", Value: body}}}
}

func TestBodyTypeInconsistentScout(t *testing.T) {
	doc := NewDetailDoc(scoutDetail("Octavia Scout", "Škoda Octavia Scout 2.0 TDI 4x4", "Limuzina"))
	if codes := flagCodes(doc); len(codes) != 1 || codes[0] != "body_type_inconsistent" {
		t.Fatalf("flags = %+v", doc.Flags)
	}
	if !strings.Contains(doc.Flags[0].Message, "Karavan") || !strings.Contains(doc.Flags[0].Message, "Limuzina") {
		t.Fatalf("message = %q", doc.Flags[0].Message)
	}
	for _, d := range []ListingDetail{
		scoutDetail("Octavia Scout", "Škoda Octavia Scout", "Karavan"),
		scoutDetail("Octavia", "Škoda Octavia 2.0 TDI", "Limuzina"),
		scoutDetail("A4", "Audi A4 allroad quattro", "Karavan"),
	} {
		if codes := flagCodes(NewDetailDoc(d)); len(codes) != 0 {
			t.Errorf("%s/%s: unexpected flags %v", d.Model.Name, d.Title, codes)
		}
	}
	if codes := flagCodes(NewDetailDoc(scoutDetail("A4", "Audi A4 allroad quattro", "Limuzina"))); len(codes) != 1 {
		t.Errorf("A4 allroad as Limuzina must be flagged via the title: %v", codes)
	}
}

func TestKMMismatchIgnoresPriceAndWarranty(t *testing.T) {
	for _, desc := range []string{"Cijena 45.000 Km", "150 000 km garancija"} {
		if codes := flagCodes(NewDetailDoc(carDetailWithKM(25000, desc))); len(codes) != 0 {
			t.Errorf("%q: unexpected flags %v", desc, codes)
		}
	}
}
