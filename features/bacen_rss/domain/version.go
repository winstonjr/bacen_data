package domain

// StoredVersion describes what the store already holds for an item key.
type StoredVersion struct {
	Hash   ContentHash
	Source Source
}

// Decision is the outcome of comparing a candidate with stored versions.
type Decision string

const (
	// DecisionInsert: unknown key, insert as current.
	DecisionInsert Decision = "insert"
	// DecisionSkip: this exact version is already the current one.
	DecisionSkip Decision = "skip"
	// DecisionNewVersion: insert as current, deprecate the previous current.
	DecisionNewVersion Decision = "new_version"
	// DecisionRestore: the candidate equals an older, deprecated version
	// (content flipped back). The primary key forbids re-inserting it, so
	// that row becomes current again and the current one is deprecated.
	DecisionRestore Decision = "restore"
	// DecisionCrossSourceMismatch: Atom and history payloads disagree on a
	// strategy not yet proven hash-compatible; warn, change nothing (S18).
	DecisionCrossSourceMismatch Decision = "cross_source_mismatch"
)

// Decide implements the versioning rules of spec §4.5.
//
//   - current: the current version for the key, or nil when the key is unknown.
//   - sameHashStored: whether (key, candidate hash) exists in any status.
//   - hashCompatible: whether the feed's history strategy is confirmed to
//     hash the same as its Atom feed.
func Decide(candidate Source, candHash ContentHash, current *StoredVersion, sameHashStored, hashCompatible bool) Decision {
	if current == nil {
		if sameHashStored {
			// Only deprecated rows exist with this hash: bring it back.
			return DecisionRestore
		}
		return DecisionInsert
	}
	if current.Hash == candHash {
		return DecisionSkip
	}
	if candidate.fromHistory() != current.Source.fromHistory() && !hashCompatible {
		return DecisionCrossSourceMismatch
	}
	if sameHashStored {
		return DecisionRestore
	}
	return DecisionNewVersion
}
