// Package yamledit writes a changed config.Config back into the YAML file it
// was loaded from while keeping the file's comments, key order and
// formatting.
//
// Apply edits only the bytes of changed scalar values and renamed upstream
// keys when nothing else changed. A structural change (a field, upstream or
// list item added or removed, or a list reordered) re-encodes the file from
// its node tree, which keeps comments and key order but drops blank lines.
// WriteFile replaces the file atomically.
package yamledit
