package domain

import (
	"reflect"
	"strings"
	"testing"
)

func TestResolveFieldsAliasRewriteWarns(t *testing.T) {
	got, warns := ResolveFields([]string{"id", "kw"}, FieldKindSearch)
	if !reflect.DeepEqual(got, []string{"id", "power_kw"}) {
		t.Fatalf("fields = %v", got)
	}
	if len(warns) != 1 || !strings.Contains(warns[0], `"kw" resolved to "power_kw"`) {
		t.Fatalf("warnings = %v", warns)
	}
}

func TestResolveFieldsUnknownWarnsAndDrops(t *testing.T) {
	got, warns := ResolveFields([]string{"id,foo_bar", "price"}, FieldKindSearch)
	if !reflect.DeepEqual(got, []string{"id", "price"}) {
		t.Fatalf("fields = %v", got)
	}
	if len(warns) != 1 || !strings.Contains(warns[0], `unknown field "foo_bar"`) || !strings.Contains(warns[0], "power_kw") {
		t.Fatalf("warnings = %v", warns)
	}
}

func TestResolveFieldsDetailDateNotAliased(t *testing.T) {
	got, warns := ResolveFields([]string{"date"}, FieldKindDetail)
	if !reflect.DeepEqual(got, []string{"date"}) || len(warns) != 0 {
		t.Fatalf("detail date: fields=%v warns=%v", got, warns)
	}
	got, warns = ResolveFields([]string{"date"}, FieldKindSearch)
	if !reflect.DeepEqual(got, []string{"created_at"}) || len(warns) != 1 {
		t.Fatalf("search date: fields=%v warns=%v", got, warns)
	}
}

func TestResolveFieldsDottedPathsAccepted(t *testing.T) {
	in := []string{"price.amount", "attributes.gorivo", "seller.type", "description_snippet", "age", "tech.cpu"}
	got, warns := ResolveFields(in, FieldKindSearch)
	if len(warns) != 0 || len(got) != len(in) {
		t.Fatalf("fields=%v warns=%v", got, warns)
	}
	_, warns = ResolveFields([]string{"bogus.path"}, FieldKindDetail)
	if len(warns) != 1 {
		t.Fatalf("bogus dotted path warns = %v", warns)
	}
}

func TestShapeSearchDocumentKeepsRequestedNullFields(t *testing.T) {
	doc := SearchDocument{SchemaVersion: SchemaVersion, Items: []SearchItem{{ID: 1, Title: "a"}}}
	shaped, err := ShapeSearchDocument(doc, []string{"id", "power_kw", "description_snippet"}, true)
	if err != nil {
		t.Fatal(err)
	}
	items := shaped.(map[string]any)["items"].([]any)
	item := items[0].(map[string]any)
	for _, k := range []string{"power_kw", "description_snippet"} {
		v, ok := item[k]
		if !ok || v != nil {
			t.Fatalf("%s must be present as null in compact output, item = %v", k, item)
		}
	}
	if _, ok := item["schema_version"]; ok {
		t.Fatalf("per-item schema_version must still be stripped: %v", item)
	}
}

func TestCompactDetailKeepsRequestedEmptyObject(t *testing.T) {
	d := &DetailDoc{ID: 9, Attributes: map[string]any{}}
	shaped, err := CompactDetailDoc(d, []string{"id", "attributes", "updated_at"}, false)
	if err != nil {
		t.Fatal(err)
	}
	m := shaped.(map[string]any)
	if v, ok := m["attributes"].(map[string]any); !ok || len(v) != 0 {
		t.Fatalf("attributes must be {} in compact output, got %#v", m)
	}
	if v, ok := m["updated_at"]; !ok || v != nil {
		t.Fatalf("updated_at must be null, got %#v", m)
	}
}

func TestFieldsNeedDetailsCardOnlyFields(t *testing.T) {
	if FieldsNeedDetails([]string{"id", "title", "price", "year", "km", "city"}) {
		t.Fatal("card-only fields must not need details")
	}
	for _, f := range []string{"power_kw", "transmission", "body", "engine_cc", "created_at", "attributes.gorivo"} {
		if !FieldsNeedDetails([]string{"id", f}) {
			t.Errorf("%s must need details", f)
		}
	}
}

func TestProjectBareAttributesFromDetail(t *testing.T) {
	item := SearchItem{ID: 1, Detail: &DetailDoc{Attributes: map[string]any{"gorivo": "Dizel"}}}
	m, err := Project(item, []string{"id", "attributes"})
	if err != nil {
		t.Fatal(err)
	}
	attrs, ok := m["attributes"].(map[string]any)
	if !ok || attrs["gorivo"] != "Dizel" {
		t.Fatalf("attributes = %#v", m["attributes"])
	}
}

func TestResolveFieldsOnlyUnknownKeepsProjection(t *testing.T) {
	got, warns := ResolveFields([]string{"views"}, FieldKindSearch)
	if len(got) != 1 || got[0] != "id" || len(warns) != 1 {
		t.Fatalf("only-unknown fields must still project (id), got %v warns %v", got, warns)
	}
}
