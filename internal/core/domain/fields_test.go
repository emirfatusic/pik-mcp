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
