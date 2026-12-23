package shopapi

// Rule: no bare strings for a closed set. The root fields the fake server
// answers, the arguments it reads and the sizes of its made-up data are
// named here once; schema.graphql is the source of the names.

// Root fields of schema.graphql.
const (
	FieldProducts         = "products"
	FieldCollections      = "collections"
	FieldFeaturedProducts = "featuredProducts"
	FieldCustomers        = "customers"
	FieldOrders           = "orders"
	FieldReports          = "reports"
	FieldLogs             = "logs"
	FieldEvents           = "events"
	FieldReviews          = "reviews"
	FieldActivity         = "activity"
	FieldInvoices         = "invoices"
)

// How many records each list holds. Products outgrow the app's stop of
// --all (1000), so the guide can show the stop.
const (
	CountProducts    = 1200
	CountCollections = 7
	CountFeatured    = 3
	CountCustomers   = 230
	CountOrders      = 145
	CountReports     = 23
	CountLogs        = 17
	CountEvents      = 41
	CountReviews     = 12
	CountActivity    = 30
	CountInvoices    = 25
)

// Page sizes: what the server answers when no size is sent, and the most
// products a page may hold (a larger first is refused, as many shop APIs
// do).
const (
	DefaultPageSize = 10
	MaxProducts     = 250
)

// Error codes the fake server answers with.
const (
	CodeBadRequest = "BAD_USER_INPUT"
	CodeUnreadable = "INVOICE_UNREADABLE"
)

// BrokenInvoice is the invoice the server fails to read: it sits on the
// second page of an invoice list, so that page has data and an error.
const BrokenInvoice = 12
