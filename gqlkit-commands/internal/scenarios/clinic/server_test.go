package clinic_test

import (
	"fmt"
	"strconv"

	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/fake"
	"github.com/ubgo/gqlkit/gqlkit-commands/internal/scenarios/harness"
)

// Resolve answers from a vet clinic: one owner and pet, five visits.
func Resolve(c *harness.Call) any {
	owner := harness.Obj{"id": "cl1", "name": "Bob", "portalPhrase": "PORTAL-PW-1"}
	pet := harness.Obj{"id": "p1", "name": "Rex", "species": "dog", "weightKg": 12.5, "tags": []any{"a"}, "owner": owner, "chip": "900"}
	visit := func(i int) harness.Obj {
		return harness.Obj{"id": fmt.Sprintf("v%d", i), "pet": pet, "at": fmt.Sprintf("2026-12-%02dT09:00:00Z", i), "state": "DONE", "priceCents": i * 100,
			"notes": nil, "accessCode": fmt.Sprintf("ACCESS-%d", i)}
	}
	switch c.Field {
	case "visits":
		from := 1
		if n, err := strconv.Atoi(fake.Str(c.Args, "cursor")); err == nil {
			from = n
		}
		limit := fake.Int(c.Args, "limit", 25)
		items := []any{}
		for i := from; i < from+limit && i <= 5; i++ {
			items = append(items, visit(i))
		}
		var next any
		if from+limit <= 5 {
			next = strconv.Itoa(from + limit)
		}
		return harness.Obj{"items": items, "next": next, "total": 5}
	case "visit":
		switch fake.Str(c.Args, "id") {
		case "closed":
			return harness.Err("the clinic is closed", "clinic.CLOSED")
		case "v1":
			return visit(1)
		}
		return nil
	case "planVisit", "recordDoses":
		return visit(1)
	case "pets":
		return fake.Window([]any{pet}, fake.Int(c.Args, "offset", 0), fake.Int(c.Args, "limit", 25))
	case "tagPets":
		return []any{pet}
	case "createPet":
		return pet
	case "stats":
		return harness.Obj{"visits": 5, "revenueCents": 1500}
	case "whoami", "resetPortalPhrase":
		return owner
	case "cancelVisits", "purgeVisits":
		return 3
	case "attachLetter":
		return true
	}
	return nil
}
