// Package operator provides structured, non-script node transformations.
//
// Every operator has a stable Type() string and Version() int. Operator
// parameters are passed as json.RawMessage and decoded strictly by the
// operator, so unknown fields are rejected. Apply methods do not mutate their
// input: they return a new slice and value-copied nodes. Operators that return
// nodes with reference-valued members must document whether those members are
// deeply copied; filter performs a deep copy of Node's maps, slices, raw JSON
// values, and pointers.
//
// Apply preserves the relative order of nodes. An empty input produces a
// non-nil empty slice. Parameter errors include a field path (for example,
// params.rules[1].match) and must not expose node credentials.
//
// Filter version 1 uses this JSON parameter shape:
//
//	{
//	  "logic": "all" | "any", // optional, defaults to "all"
//	  "rules": [{
//	    "field": "name" | "protocol" | "server" | "sourceName" | "sourceType",
//	    "match": "contains" | "prefix" | "suffix" | "equals" | "regex",
//	    "value": "non-empty string",
//	    "caseSensitive": true | false, // optional, defaults to false
//	    "invert": true | false // optional, defaults to false
//	  }]
//	}
//
// Filter requires 1 to 64 rules. Values are limited to 512 Unicode characters
// and reject ASCII control characters (U+0000 through U+001F and U+007F).
// A node is retained when all rules match, or when any rule matches according
// to logic; invert negates an individual rule. Literal match modes never treat
// value as a regular expression. sourceName and sourceType read node.Source.
//
// Regex values use Go's RE2 engine: matching is linear-time and does not
// support JavaScript-style lookahead or backreferences. When caseSensitive is
// false, filter prepends the global (?i) flag to the user's expression without
// rewriting its other flag groups. Invalid expressions are reported at the
// corresponding params.rules[index].value path.
//
// Rename version 1 uses mode (default "template"), template, pattern,
// replacement, caseSensitive (default false), prefix, suffix, and trim
// (default true). Template placeholders are {name}, {index} (1-based),
// {index0}, {protocol}, {server}, {port}, {sourceName}, and {sourceType};
// {{ and }} emit literal braces. Templates are limited to 256 runes, RE2
// patterns to 512, and final names to 256. Replacement references follow
// Go regexp.Expand ($1 and ${name}); JavaScript $&, $`, and $' are not special
// and remain literal text (Go ExpandString semantics). Prefix/suffix wrap the
// generated name before trimming. Empty/control-containing results fail at
// nodes[index].name. Duplicate names gain " 2", " 3", etc.; future natural
// names are reserved so generated suffixes do not claim them.
//
// Dedupe version 1 accepts {"mode":"connection"|"name"|"connectionAndName",
// "keep":"first"|"last"}; both are optional and default to connection/first.
// Params may be omitted (nil) or an object: {} uses defaults; explicit null and
// empty raw JSON are rejected like filter and rename parameters. Every node is normalized
// and validated before comparison; invalid nodes fail at nodes[index] without
// exposing values. Connection equality covers normalized protocol, server,
// port, all Auth, Transport, TLS, and ProtocolOptions fields. Name is trimmed
// and compared exactly (case-sensitive) in name mode and additionally in
// connectionAndName mode. keep=last replaces the node in its first occurrence's
// output position. Normalize lowercases server, UUID, cipher, flow, and selected
// option fields; comparison also ignores one trailing server dot. Header key
// casing is canonicalized, while ALPN order remains significant after Normalize
// removes blanks/duplicates. UDP nil, false, and true remain distinct. ID,
// Source, and Extensions never affect equality. Extensions are excluded because
// unknown extension data may affect connection behavior and cannot be safely
// interpreted as proof of equivalence. Protocol-specific Normalize rules apply
// before keys are built.
// Sort version 1 accepts {"keys":[{"field":"name"|"protocol"|"server"|
// "port"|"sourceName"|"sourceType"|"sourceIndex", "order":"asc"|"desc"}]}
// keys is limited to 1-8 unique fields; order defaults to asc. Omitted params
// or {} defaults to name asc. An empty keys array and unknown fields are errors.
// Sorting is stable and deep-copies nodes. Strings compare case-sensitively by
// UTF-8 byte lexicographic order, with no locale, pinyin, or natural-number
// sorting. port and sourceIndex compare numerically. Missing sourceIndex is -1,
// so it is first in asc and last in desc. desc reverses only its key comparison;
// equal-key nodes retain input order. Thus identical sort keys are intentionally
// input-order dependent, while all non-equal key tuples have a deterministic
// total order without random or time-based behavior.
package operator
