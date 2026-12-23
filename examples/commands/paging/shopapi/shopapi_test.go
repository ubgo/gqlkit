package shopapi

import "testing"

// TestPagesCoverEveryRecord reads each list the way a client would and
// checks every record comes back once, so the fake data is sound before
// the shop's own tests rely on it.
func TestPagesCoverEveryRecord(t *testing.T) {
	read := func(field, sizeArg, posArg string, size, count int, pos func(page any, n int) any, items func(page any) []any) {
		t.Helper()
		vars := map[string]any{sizeArg: float64(size)}
		seen := 0
		for n := 0; n < count+1; n++ {
			data, errs := answer(field, args{vars})
			if len(errs) > 0 {
				t.Fatalf("%s: %v", field, errs)
			}
			got := items(data)
			seen += len(got)
			p := pos(data, n+1)
			if p == nil {
				break
			}
			vars[posArg] = p
		}
		if seen != count {
			t.Errorf("%s: %d records, want %d", field, seen, count)
		}
	}
	obj := func(key string) func(any) []any {
		return func(p any) []any { return p.(map[string]any)[key].([]any) }
	}
	cursor := func(key string) func(any, int) any {
		return func(p any, _ int) any { return p.(map[string]any)[key] }
	}
	read(FieldProducts, "first", "after", MaxProducts, CountProducts,
		func(p any, _ int) any { return p.(map[string]any)["pageInfo"].(map[string]any)["endCursor"] }, obj("nodes"))
	read(FieldCustomers, "limit", "after", 50, CountCustomers, cursor("nextCursor"), obj("customers"))
	read(FieldEvents, "maxResults", "nextToken", 20, CountEvents, cursor("nextToken"), obj("items"))
	read(FieldReviews, "pageSize", "pageToken", 5, CountReviews, cursor("nextPageToken"), obj("reviews"))
	read(FieldReports, "pageSize", "pageNo", 10, CountReports, func(p any, n int) any {
		if n >= p.(map[string]any)["totalPages"].(int) {
			return nil
		}
		return float64(n + 1)
	}, obj("rows"))
	read(FieldLogs, "perPage", "page", 5, CountLogs, func(p any, n int) any {
		if !p.(map[string]any)["hasMore"].(bool) {
			return nil
		}
		return float64(n)
	}, obj("entries"))
}

// TestProductsRefuseLargePages checks the server's page maximum, which the
// shop's hook states as Max.
func TestProductsRefuseLargePages(t *testing.T) {
	if _, errs := answer(FieldProducts, args{map[string]any{"first": float64(MaxProducts + 1)}}); len(errs) != 1 {
		t.Fatalf("first above %d: %v", MaxProducts, errs)
	}
}
