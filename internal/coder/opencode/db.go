package opencode

import "github.com/marein/dev-cockpit/internal/coder"

// databaseQuery reads opencode's database directly, see coder.SQLiteQuery.
// `opencode db` would boot opencode's JavaScript runtime for every look at the
// store, about half a second, the direct read answers in under a millisecond.
var databaseQuery = coder.SQLiteQuery
