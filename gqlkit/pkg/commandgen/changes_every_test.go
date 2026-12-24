package commandgen

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ubgo/gqlkit/gqlkit/pkg/commandspec"
)

// everySetting is a list that sets every field a list has, each where it
// does something: the guard below changes one at a time.
func everySetting() *commandspec.List {
	field := func(name, typ, kind string) *commandspec.InputField {
		return &commandspec.InputField{Name: name, Type: typ, Kind: kind}
	}
	l := &commandspec.List{
		App: commandspec.App{Name: "acme", Summary: "Boats"},
		Values: map[string]*commandspec.Value{
			"region": {Flag: commandspec.Ptr("region"), Short: "r", Default: commandspec.Ptr("north"), Doc: "The region."},
			"fleet":  {Flag: commandspec.Ptr("fleet"), Fallback: &commandspec.Fallback{Query: "{ fleets { id } }", Pick: ".fleets[0].id"}},
		},
		Arguments: map[string]*commandspec.ListBinding{
			"fleetId": {Resolve: &commandspec.Resolve{Uses: []string{"fleet", "region"}, Query: "query($fleet: String!) { fleet(slug: $fleet) { id } }", Pick: ".fleet.id", NotFound: "no fleet {fleet}", Cache: commandspec.CacheRun}},
		},
		Output: commandspec.Output{Default: commandspec.OutputDefault{TTY: commandspec.FormatJSON}, Formats: map[string]*commandspec.Format{
			"csv":  {Kind: commandspec.FormatTable, From: ".items", Columns: []commandspec.Column{{Title: "ID", Path: ".id", Width: 8}, {Title: "LABEL", Path: ".label"}, {Title: "MARK", Func: MarkBoat}}},
			"env":  {Kind: commandspec.FormatKeyValue, From: ".items", Key: ".id", Value: ".label", Style: commandspec.KVDotenv},
			"ids":  {Kind: commandspec.FormatLines, Path: ".items[].id"},
			"note": {Kind: commandspec.FormatTemplate, Text: "{{.id}}"},
			"own":  {Kind: commandspec.FormatGo, Name: "own"},
		}},
		Secrets: commandspec.Secrets{Fields: []string{"Boat.key", "Boat.pin"}, When: map[string]string{"Boat.pin": "hidden"}, AlwaysMask: []string{"pin"},
			Types: map[string]map[string]commandspec.SecretField{"Boat": {"key": {Type: "String!", By: []string{"Boat.key"}}, "pin": {Type: "String", By: []string{"Boat.pin"}}}}},
		Paging: commandspec.Paging{
			Relay:    &commandspec.RelayPaging{First: "first", After: "after", PageInfo: "pageInfo", HasNext: "hasNextPage", End: "endCursor", Items: []string{"nodes"}},
			Cursor:   &commandspec.CursorPaging{Limit: []string{"limit"}, Cursor: []string{"cursor"}, Next: []string{"next"}, Items: "items"},
			Offset:   &commandspec.OffsetPaging{Limit: []string{"limit"}, Offset: []string{"offset"}, Items: "items"},
			PageSize: 20, MaxItems: 500,
		},
		Errors: commandspec.Errors{
			Exact: map[string]int{"GONE": 5}, Prefix: map[string]int{"AUTH_": 4}, Segment: map[string]int{"LIMIT": 70}, HTTP: map[string]int{"404": 5},
			Exits: map[string]string{"70": "over the limit"}, Messages: map[string]string{"GONE": "It is gone."},
		},
		Hooks:          commandspec.Hooks{Before: []commandspec.HookRef{{Hook: "check", Commands: []string{"*"}}}, After: []commandspec.HookRef{{Hook: "log", Commands: []string{"*"}}}},
		Groups:         map[string][]string{"boat": {"b"}},
		GroupSummaries: map[string]string{"boat": "Boats of a fleet"},
		ListVerb:       "ls",
		Inputs: map[string]*commandspec.InputType{
			"BoatInput": {Fields: []*commandspec.InputField{
				{Name: "label", Type: "String", Kind: commandspec.ArgString, HasDefault: true, Default: "new"},
				{Name: "mode", Type: "Mode", Kind: commandspec.ArgEnum, Choices: []string{"SAIL", "ROW"}},
				field("built", "Date", commandspec.ArgDate), field("crew", "CrewInput", commandspec.ArgObject),
			}},
			"CrewInput": {Fields: []*commandspec.InputField{field("chief", "String!", commandspec.ArgString), {Name: "mate", Type: "String", Kind: commandspec.ArgString, HasDefault: true, Default: "Bo"}}},
		},
		Types:    map[string]*commandspec.InputField{"Color": {Type: "Color", Kind: commandspec.ArgEnum, Choices: []string{"RED"}}},
		Outputs:  map[string]map[string]string{"Boat": {"id": "ID!", "label": "String", "key": "String", "pin": "String", "hidden": "Boolean", "tags": "[String!]", "size": "Int"}, "BoatPage": {"items": "[Boat!]!", "next": "String", "more": "Boolean", "total": "Int"}},
		AppFlags: &commandspec.FlagSettings{Flags: map[string]commandspec.FlagSetting{commandspec.FlagJQ: {Name: "query", Short: "q"}, commandspec.FlagYes: {Everywhere: true}, commandspec.FlagNoHeaders: {Off: true}}, ClashPrefix: "app-"},
	}
	page := "query($limit: Int, $cursor: String, $offset: Int, $page: Int) { %s(limit: $limit, cursor: $cursor, offset: $offset, page: $page) { items { id label key pin hidden tags size } next more total } }"
	paged := func(name, root string, p commandspec.PagingSpec) *commandspec.Command {
		c := &commandspec.Command{
			Name: name, Kind: commandspec.KindQuery, Field: root, Returns: "BoatPage!", List: true, Document: fmt.Sprintf(page, root), SelectPlaceholder: "id label key pin hidden tags size",
			Args: []*commandspec.Arg{
				{Name: "limit", Var: "limit", Type: "Int", Kind: commandspec.ArgInt, Global: commandspec.FlagLimit, Default: 20.0},
				{Name: "cursor", Var: "cursor", Type: "String", Kind: commandspec.ArgString, Flag: "cursor"},
				{Name: "offset", Var: "offset", Type: "Int", Kind: commandspec.ArgInt, Flag: "offset"},
				{Name: "page", Var: "page", Type: "Int", Kind: commandspec.ArgInt, Flag: "page"},
			},
			Paging: &p, Answer: &commandspec.AnswerTypes{Lists: []string{"items[]", "items.tags[]"}, Any: []string{"items.meta"}, Scalars: map[string]string{"items.size": "Int"}},
			SecretPaths: []string{".items[].key", ".items[].pin"}, SecretWhen: map[string]string{".items[].pin": "hidden"}, SelectSecrets: []string{"Boat.key", "Boat.pin"},
		}
		return c
	}
	l.Commands = []*commandspec.Command{
		paged("boat ls", "boats", commandspec.PagingSpec{Style: commandspec.PagingCursor, Limit: "limit", Cursor: "cursor", Next: ".next", HasNext: ".more", Items: ".items", Keep: []string{"id"}, Max: 100}),
		paged("ship ls", "ships", commandspec.PagingSpec{Style: commandspec.PagingPage, Limit: "limit", Page: "page", TotalPages: ".total", Start: commandspec.Ptr(1), Items: ".items"}),
		paged("raft ls", "rafts", commandspec.PagingSpec{Style: commandspec.PagingOffset, Limit: "limit", Offset: "offset", Items: ".items"}),
		{
			Name: "boat add", Aliases: []string{"new"}, Kind: commandspec.KindMutation, Field: "addBoat", Summary: "Add a boat", Doc: "Adds it.", Examples: []string{"acme boat add"}, Hidden: true, Sensitive: true,
			Returns: "Boat", Document: "mutation($a: Int) { addBoat(a: $a) { id label } }", SelectPlaceholder: "id label", Values: []string{"region", "fleet"}, NoFlags: []string{commandspec.FlagDryRun}, Secrets: commandspec.SecretsShow,
			SecretPaths: []string{".label"},
			Args: []*commandspec.Arg{
				{Name: "id", Var: "id", Type: "ID!", Kind: commandspec.ArgString, Required: true, Flag: "id", FlagYields: true, Positional: 1, Doc: "The id."},
				{Name: "tags", Var: "tags", Type: "[String!]", Kind: commandspec.ArgString, List: true, Flag: "tags", Positional: 2, Variadic: true},
				{Name: "at", Var: "at", Type: "When", Kind: commandspec.ArgTime, Flag: "at", Short: "a", Default: "7d", SendDefault: true},
				{Name: "mode", Var: "mode", Type: "Mode", Kind: commandspec.ArgEnum, Choices: []string{"SAIL", "ROW"}, Flag: "mode"},
				{Name: "cells", Var: "cells", Type: "[[Mode!]!]", Kind: commandspec.ArgJSON, Flag: "cells", Items: &commandspec.InputField{Type: "Mode", Kind: commandspec.ArgEnum, Choices: []string{"SAIL", "ROW"}}},
				{Name: "key", Var: "key", Type: "String", Kind: commandspec.ArgString, Flag: "key", Secret: true},
				{Name: "cert", Var: "cert", Type: "String", Kind: commandspec.ArgString, Flag: "cert", File: true},
				{Name: "engine", Var: "engine", Type: "Mode", Kind: commandspec.ArgEnum, Choices: []string{"SAIL", "ROW"}, Bool: &commandspec.BoolMap{Flag: "motor", True: "ROW", False: "SAIL"}, Flag: "motor"},
				{Name: "dry", Var: "dry", Type: "Boolean", Kind: commandspec.ArgBool, Invert: &commandspec.Invert{Flag: "wet"}, Flag: "wet"},
				{Name: "fleetId", Var: "fleetId", Type: "ID", Kind: commandspec.ArgString, Source: &commandspec.ArgSource{Resolve: "fleetId"}, Flag: "fleet-id", HiddenFlag: true},
				{Name: "berthId", Var: "berthId", Type: "ID!", Kind: commandspec.ArgString, Required: true, Source: &commandspec.ArgSource{Resolve: "fleetId"}},
				{Name: "area", Var: "area", Type: "String", Kind: commandspec.ArgString, Source: &commandspec.ArgSource{Value: "region"}},
				{Name: "boat", Var: "boat", Type: "BoatInput", Kind: commandspec.ArgObject, Flag: "boat-json", Needs: []string{"crew.chief"}},
				{Name: "boat.label", Var: "boat", Field: "label", Type: "String", Kind: commandspec.ArgString, Flag: "label", Default: "new"},
			},
			Confirm: &commandspec.Confirm{Message: "Add {id}?", When: ".id", If: OnBoat, Match: "id"},
			Output: &commandspec.CommandOutput{
				Default: commandspec.FormatTable, FormatFlag: "format", FormatShort: "f", Formats: []string{commandspec.FormatJSON, commandspec.FormatTable, "one", "env"},
				Define: map[string]*commandspec.Format{"one": {Kind: commandspec.FormatLines, Path: ".id"}, "env": {Kind: commandspec.FormatKeyValue, Key: ".id", Value: ".label", Style: commandspec.KVShell}}, From: ".", Columns: []commandspec.Column{{Title: "ID", Path: ".id"}, {Title: "LABEL", Path: ".label"}},
			},
		},
		{Name: "boat get", Kind: commandspec.KindQuery, Field: "boat", Returns: "Boat", Document: "{ boat { id label key } }", SelectPlaceholder: "id label key", SecretPaths: []string{".key"}, SelectSecrets: []string{"Boat.key"}, Confirm: &commandspec.Confirm{When: ".id"}, Custom: &commandspec.CustomSpec{Mode: commandspec.ModeReplace, Select: true}},
		{Name: "boat sail", Kind: commandspec.KindCustom, Custom: &commandspec.CustomSpec{Mode: commandspec.ModeAdd, Positional: []string{"to"}, MoreArgs: true, Passthrough: true, Flags: map[string]*commandspec.CustomFlag{
			"speed": {Type: commandspec.CustomFlagString, Doc: "How fast.", Short: "s", Required: true, Choices: []string{"slow", "fast"}},
		}}},
	}
	commandspec.FillList(l)
	return l
}

// MarkBoat and OtherMark are columns in Go a list refers to.
func MarkBoat(map[string]any) string { return "" }

func OtherMark(map[string]any) string { return "" }

// fieldEdit is one change of one field of a list: field is Type.Field, how is
// gone, less (an entry fewer), none (no
// entry) or other. A struct has no change of its own.
type fieldEdit struct {
	field, how string
	make       func(l *commandspec.List)
}

// nextOf are the closed sets a field takes its other value from.
var nextOf = map[string][]string{
	"Command.Kind": commandspec.KindValues, "Arg.Kind": commandspec.ArgKindValues, "InputField.Kind": commandspec.ArgKindValues, "Resolve.Cache": commandspec.CacheValues,
	"Lists.Comma": commandspec.CommaValues, "Output.Pretty": commandspec.PrettyValues, "TableConfig.Time": commandspec.TimeValues, "Format.Kind": commandspec.FormatKindValues,
	"Format.Style": commandspec.KVStyleValues, "Command.Secrets": commandspec.SecretsValues, "PagingSpec.Style": commandspec.PagingStyleValues, "CustomSpec.Mode": commandspec.ModeValues,
	"CustomFlag.Type": commandspec.CustomFlagValues,
}

// fieldEdits are the changes of everything below the value at reads: at finds
// the same place in a copy of the list.
func fieldEdits(field string, v reflect.Value, at func(l *commandspec.List) reflect.Value) []fieldEdit {
	var out []fieldEdit
	set := func(how string, to func(old reflect.Value) reflect.Value) {
		out = append(out, fieldEdit{field, how, func(l *commandspec.List) { p := at(l); p.Set(to(p)) }})
	}
	zero := func(old reflect.Value) reflect.Value { return reflect.Zero(old.Type()) }
	switch v.Kind() {
	case reflect.Struct:
		for i := range v.NumField() {
			f := v.Type().Field(i)
			if f.Type.Kind() == reflect.Struct { // its fields are what changes
				out = append(out, fieldEdit{field: v.Type().Name() + "." + f.Name})
			}
			out = append(out, fieldEdits(v.Type().Name()+"."+f.Name, v.Field(i), func(l *commandspec.List) reflect.Value { return at(l).Field(i) })...)
		}
	case reflect.Pointer:
		if v.IsNil() {
			return nil
		}
		if v.Elem().Kind() == reflect.Struct {
			set("gone", zero)
			return append(out, fieldEdits(field, v.Elem(), func(l *commandspec.List) reflect.Value { return at(l).Elem() })...)
		}
		return fieldEdits(field, v.Elem(), func(l *commandspec.List) reflect.Value { return at(l).Elem() })
	case reflect.Slice:
		if v.Len() == 0 {
			return nil
		}
		set("less", func(old reflect.Value) reflect.Value { return old.Slice(0, old.Len()-1) })
		set("none", zero)
		for i := range v.Len() {
			out = append(out, fieldEdits(field, reflect.Indirect(v.Index(i)), func(l *commandspec.List) reflect.Value { return reflect.Indirect(at(l).Index(i)) })...)
		}
	case reflect.Map:
		if v.Len() > 0 {
			set("none", zero)
		}
		for _, k := range v.MapKeys() {
			out = append(out, fieldEdit{field, "less", func(l *commandspec.List) { at(l).SetMapIndex(k, reflect.Value{}) }})
			if v.MapIndex(k).Kind() == reflect.Pointer {
				out = append(out, fieldEdits(field, v.MapIndex(k).Elem(), func(l *commandspec.List) reflect.Value { return at(l).MapIndex(k).Elem() })...)
				continue
			}
			// An entry of a map is changed in a copy that is put back.
			var entry reflect.Value
			for _, e := range fieldEdits(field, v.MapIndex(k), func(*commandspec.List) reflect.Value { return entry }) {
				out = append(out, fieldEdit{e.field, e.how, func(l *commandspec.List) {
					entry = reflect.New(v.Type().Elem()).Elem()
					entry.Set(at(l).MapIndex(k))
					e.make(l)
					at(l).SetMapIndex(k, entry)
				}})
			}
		}
	case reflect.String:
		if v.String() == "" {
			return nil
		}
		set("gone", zero)
		set("other", func(old reflect.Value) reflect.Value {
			to := old.String() + "z"
			if field == "Command.Document" {
				to = strings.Replace(old.String(), " label", "", 1)
			}
			if all := nextOf[field]; all != nil {
				to = all[(slices.Index(all, old.String())+1)%len(all)]
			}
			return reflect.ValueOf(to).Convert(old.Type())
		})
	case reflect.Bool:
		set("other", func(old reflect.Value) reflect.Value { return reflect.ValueOf(!old.Bool()) })
	case reflect.Int:
		set("other", func(old reflect.Value) reflect.Value { return reflect.ValueOf(int(old.Int()) + 1) })
	case reflect.Interface, reflect.Func:
		if v.IsNil() {
			return nil
		}
		set("gone", zero)
		set("other", func(old reflect.Value) reflect.Value {
			switch old.Interface().(type) {
			case commandspec.ConfirmFunc:
				return reflect.ValueOf(commandspec.ConfirmFunc(OtherBoat))
			case commandspec.ColumnFunc:
				return reflect.ValueOf(commandspec.ColumnFunc(OtherMark))
			case string:
				return reflect.ValueOf("30d")
			}
			return reflect.ValueOf(3.0)
		})
	default:
		panic("no edit for " + field + ", a " + v.Kind().String())
	}
	return out
}

// Why a change of a field of the list needs no line.
const (
	forPeople = "text for people: no script reads it"
	appsCode  = "what the app's Go code does; the list holds only its name"
	fromOther = "the generator computes it from other fields, whose own lines tell"
	olderList = "every list has it filled: without it the list is an older one, which says nothing"
	hookNames = "names the generator finds pages by; what it found is in Command.Paging"
	pageParts = "how the runner follows the pages; the items are the same, and the arguments' own lines tell of their flags and defaults"
)

// notCompared are the fields whose change gives no line, "Type.Field" or
// one change of it ("Type.Field gone"), and why.
var notCompared = map[string]string{
	"App.Name": forPeople, "App.Summary": forPeople, "Value.Doc": forPeople, "List.GroupSummaries": forPeople, "Command.Summary": forPeople, "Command.Doc": forPeople,
	"Command.Examples": forPeople, "CustomFlag.Doc": forPeople, "Arg.Doc": forPeople, "Confirm.Message": forPeople, "Resolve.NotFound": forPeople,
	"Errors.Messages":     "text for people; the error's code and exit code are the same",
	"OutputDefault.TTY":   "how an answer looks on a terminal; a script reads a pipe",
	"Command.Hidden":      "help leaves it out; it runs all the same",
	"Arg.HiddenFlag":      "help leaves it out; it is taken all the same",
	"Agents.LlmsTxt":      "where the generator writes the page; no command reads it",
	"Agents.LlmsTxt gone": olderList,

	"HookRef.Hook": appsCode, "HookRef.Commands": appsCode, "Hooks.Before": appsCode, "Hooks.After": appsCode, "Command.Sensitive": appsCode,
	"CustomSpec.Mode": appsCode, "Confirm.If other": appsCode, "Column.Func other": appsCode,

	"Command.List": fromOther, "Command.SelectPlaceholder": fromOther, "Command.Answer": fromOther, "AnswerTypes.Lists": fromOther, "AnswerTypes.Any": fromOther, "AnswerTypes.Scalars": fromOther,
	"Command.SelectSecrets": fromOther, "Secrets.AlwaysMask": fromOther, "Secrets.Types": fromOther, "SecretField.Type": fromOther, "SecretField.By": fromOther, "List.Types": fromOther, "Arg.Needs": fromOther, "Arg.List": fromOther, "Arg.Global": fromOther, "Arg.FlagYields": fromOther,
	"Arg.Items gone": olderList, "BoolMap.Flag": "Arg.Flag is the same name, and its line tells", "Invert.Flag": "Arg.Flag is the same name, and its line tells",
	"Arg.Var": "Arg.Name is made of it, and its line tells", "Arg.Field": "Arg.Name is made of it, and its line tells",
	"Arg.SendDefault":   "who applies the default, the runner or the server; the default is the same",
	"Resolve.Cache":     "how often a lookup is sent; it finds the same",
	"Errors.Exits less": "a code no error is mapped to any more, which the mapping's line tells", "Errors.Exits none": "codes no error is mapped to any more, which the mapping's line tells",
	"List.Inputs none": olderList, "List.Outputs none": olderList, "Arg.Choices none": olderList, "InputField.Choices none": olderList,

	"Paging.PageSize": pageParts, "PagingSpec.Style": pageParts, "PagingSpec.Limit": pageParts, "PagingSpec.Cursor": pageParts, "PagingSpec.Offset": pageParts, "PagingSpec.Page": pageParts, "PagingSpec.Next": pageParts,
	"PagingSpec.HasNext": pageParts, "PagingSpec.TotalPages": pageParts, "PagingSpec.Start": pageParts, "PagingSpec.Max": pageParts, "PagingSpec.Keep": fromOther,
	"Paging.Relay": hookNames, "Paging.Cursor": hookNames, "Paging.Offset": hookNames,
	"RelayPaging.First": hookNames, "RelayPaging.After": hookNames, "RelayPaging.PageInfo": hookNames, "RelayPaging.HasNext": hookNames, "RelayPaging.End": hookNames, "RelayPaging.Items": hookNames,
	"CursorPaging.Limit": hookNames, "CursorPaging.Cursor": hookNames, "CursorPaging.Next": hookNames, "CursorPaging.Items": hookNames,
	"OffsetPaging.Limit": hookNames, "OffsetPaging.Offset": hookNames, "OffsetPaging.Items": hookNames,

	"Lists.Comma gone": olderList, "OutputDefault.Pipe gone": olderList, "Output.Pretty gone": olderList, "TableConfig.Time gone": olderList, "Errors.CodePath gone": olderList, "Secrets.Mask gone": olderList,
	"List.Outputs gone": olderList, "List.Outputs less": olderList, "Arg.Type gone": olderList, "Command.Returns gone": olderList, "Command.Document gone": olderList, "CustomFlag.Type gone": olderList,
}

// Blind test 8 (J20): eight settings whose change alters what a script
// gets gave no line, and an author takes silence for "nothing breaks".
// Every field a list has is changed on its own, both ways, and gives a line
// at some place it is at, or is in notCompared with the reason. A field
// added to the list fails until one of the two is done.
func TestEveryFieldOfTheListIsComparedOrExcused(t *testing.T) {
	t.Parallel()
	base := everySetting()
	lines := map[string]map[string]int{} // by field, by change
	for _, e := range fieldEdits("List", reflect.ValueOf(base), func(l *commandspec.List) reflect.Value { return reflect.ValueOf(l) }) {
		if e.field == "List" {
			continue // the whole list
		}
		if lines[e.field] == nil {
			lines[e.field] = map[string]int{}
		}
		if e.make == nil {
			continue
		}
		cur := commandspec.Clone(base)
		e.make(cur)
		lines[e.field][e.how] += len(changesBetween(base, cur)) + len(changesBetween(cur, base))
	}
	used := map[string]bool{}
	for _, f := range listFields(reflect.TypeFor[commandspec.List](), map[reflect.Type]bool{}) {
		if lines[f] == nil {
			t.Errorf("everySetting does not set %s, so nothing says whether its change is told", f)
		}
		silent := 0
		for _, how := range sortedKeys(lines[f]) {
			key := f + " " + how
			if notCompared[key] != "" {
				used[key] = true
			}
			if lines[f][how] > 0 {
				if notCompared[key] != "" {
					t.Errorf("a change of %s (%s) gives a line, and notCompared says it needs none", f, how)
				}
				continue
			}
			silent++
			if notCompared[f] == "" && notCompared[key] == "" {
				t.Errorf("a change of %s (%s) gives no line in Changes: compare it, or say in notCompared why no script can see it", f, how)
			}
		}
		if used[f] = silent > 0; !used[f] && notCompared[f] != "" {
			t.Errorf("every change of %s gives a line, and notCompared says it needs none", f)
		}
	}
	for key := range notCompared {
		if !used[key] {
			t.Errorf("notCompared names %s, which no list has or no edit makes", key)
		}
	}
}

func changesBetween(old, cur *commandspec.List) []SummaryChange {
	var mount commandspec.MountInput
	if f := cur.AppFlags; f != nil {
		mount.Flags, mount.ClashPrefix = f.Flags, f.ClashPrefix
	}
	return listChanges(old, cur, mount)
}
