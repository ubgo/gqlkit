package commandspec

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// TestFormatSettingsAreReadOrRefused (class guard): every setting of Format
// × every kind. One the kind reads passes; any other is refused by name,
// since the runner would ignore it. A setting added to Format without a
// decision here fails.
func TestFormatSettingsAreReadOrRefused(t *testing.T) {
	reads := map[string]string{
		FormatJSON: "", FormatYAML: "", FormatTable: "Columns From", FormatKeyValue: "Key Value From Style",
		FormatLines: "Path", FormatTemplate: "Text", FormatGo: "Name Columns",
	}
	typ := reflect.TypeFor[Format]()
	for _, kind := range FormatKindValues {
		want, ok := reads[kind]
		if !ok {
			t.Errorf("no decision for the kind %s", kind)
		}
		for i := range typ.NumField() {
			name := typ.Field(i).Name
			if name == "Kind" {
				continue
			}
			f := Format{Kind: kind}
			switch field := reflect.ValueOf(&f).Elem().Field(i); field.Kind() {
			case reflect.String:
				field.SetString("id")
			case reflect.Slice:
				field.Set(reflect.MakeSlice(field.Type(), 1, 1))
			default:
				t.Fatalf("Format.%s: a kind of setting this test cannot set", name)
			}
			ck := &checker{list: &List{}}
			ck.format("Output.Formats.x", &f)
			refused := strings.Contains(fmt.Sprint(errors.Join(ck.errs...)), "Output.Formats.x: "+kind+" reads no "+name)
			if refused == slices.Contains(strings.Fields(want), name) {
				t.Errorf("%s with %s set: refused %v", kind, name, refused)
			}
		}
	}
}
