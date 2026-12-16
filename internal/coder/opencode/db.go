package opencode

import "github.com/marein/dev-cockpit/internal/coder"

// databaseQuery reads opencode's database directly, see coder.SQLiteQuery.
// The direct read replaced `opencode db --format json` because every CLI call
// boots opencode's JavaScript runtime first, ~550ms for every look at the
// store; the direct read answers in under a millisecond (measured against the
// live database), in the shape the CLI answered.
var databaseQuery = coder.SQLiteQuery
