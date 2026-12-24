// Package store is the shop API kept in memory: a commands.Sender that
// answers each operation from a small catalog, so the example runs with no
// server. It answers by operation name and, like a server, with only the
// fields the document selects. A real app sends the document to its API
// with commands.HTTPSender (see examples/commands/acme).
package store

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	commands "github.com/ubgo/gqlkit/gqlkit-commands"
)

// Widget is one widget of the catalog, as the API answers it.
type Widget struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	Color             string   `json:"color"`
	Tags              []string `json:"tags"`
	PriceCents        int      `json:"priceCents"`
	InternalCostCents int      `json:"internalCostCents"`
	Size              *Size    `json:"size"`
	Archived          bool     `json:"archived"`
}

// Size is a widget's size in millimetres.
type Size struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// Store is the catalog. Each run of the example starts from New, so a
// change lasts one command.
type Store struct {
	widgets []*Widget
}

// New is the demo catalog.
func New() *Store {
	return &Store{widgets: []*Widget{
		{ID: "w1", Name: "Sprocket", Color: "RED", Tags: []string{"metal"}, PriceCents: 1200, InternalCostCents: 400, Size: &Size{Width: 40, Height: 40}},
		{ID: "w2", Name: "Gizmo", Color: "BLUE", Tags: []string{}, PriceCents: 2500, InternalCostCents: 900},
		{ID: "w3", Name: "Doohickey", Color: "GREEN", Tags: []string{"sale"}, PriceCents: 800, InternalCostCents: 300},
	}}
}

// Send answers one request of the runner.
func (s *Store) Send(_ context.Context, _ *cobra.Command, req commands.Request) (*commands.Response, error) {
	var vars map[string]any
	if err := json.Unmarshal(req.Variables, &vars); err != nil {
		return nil, err
	}
	data, err := s.answer(req.Operation, vars)
	if err == nil {
		data, err = selectFields(req.Document, data)
	}
	if err != nil {
		return &commands.Response{Errors: []commands.GraphQLError{{Message: err.Error(), Code: "BAD_REQUEST"}}}, nil
	}
	body, err := json.Marshal(map[string]any{req.Operation: data})
	if err != nil {
		return nil, err
	}
	return &commands.Response{Data: body}, nil
}

// answer is the value of one root field.
func (s *Store) answer(op string, vars map[string]any) (any, error) {
	switch op {
	case "widgets":
		return s.list(str(vars["color"])), nil
	case "widget":
		return s.find(str(vars["id"])), nil
	case "widgetCount":
		return len(s.widgets), nil
	case "help":
		return "Topics: widgets, orders. Run shop help-topic --topic widgets.", nil
	case "salesReport":
		return "Sales for " + str(vars["period"]) + ": 3 widgets, 45.00 total.", nil
	case "createWidget":
		return s.create(vars["input"])
	case "tagWidgets":
		return s.tag(str(vars["tag"]), vars["ids"])
	case "deleteWidget":
		return s.find(str(vars["id"])) != nil, nil
	case "archiveWidgets":
		return len(s.list(str(vars["color"]))), nil
	case "resetDemo":
		return true, nil
	}
	return nil, fmt.Errorf("the shop has no operation %s", op)
}

// list is the widgets of one color, or all with color "".
func (s *Store) list(color string) []*Widget {
	return slices.DeleteFunc(slices.Clone(s.widgets), func(w *Widget) bool { return color != "" && w.Color != color })
}

// find is the widget with the id, or nil.
func (s *Store) find(id string) *Widget {
	for _, w := range s.widgets {
		if w.ID == id {
			return w
		}
	}
	return nil
}

// create adds a widget from a WidgetInput.
func (s *Store) create(input any) (*Widget, error) {
	b, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	w := &Widget{Color: "RED", Tags: []string{}}
	if err := json.Unmarshal(b, w); err != nil {
		return nil, err
	}
	w.ID = fmt.Sprintf("w%d", len(s.widgets)+1)
	s.widgets = append(s.widgets, w)
	return w, nil
}

// tag adds the tag to every widget of ids.
func (s *Store) tag(tag string, ids any) ([]*Widget, error) {
	list, _ := ids.([]any)
	var out []*Widget
	for _, id := range list {
		w := s.find(str(id))
		if w == nil {
			return nil, fmt.Errorf("no widget %v", id)
		}
		w.Tags = append(w.Tags, tag)
		out = append(out, w)
	}
	return out, nil
}

// str is a variable as text ("" when unset).
func str(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}
