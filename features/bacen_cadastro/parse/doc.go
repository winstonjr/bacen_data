// Package parse turns a Unicad ZIP (one .xls or .xlsx spreadsheet) into rows.
// It is pure: no I/O beyond the bytes it is given, no database, so stored ZIPs
// can be re-parsed when the parser version changes (spec §4.3, K16).
package parse
