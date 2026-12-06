# ADR 0002: Spec hash v2 and its migration

- Status: accepted (2026-12-06)
- Gap: G3 in [the M0 evidence matrix](../validation/m0-evidence-matrix.md);
  owner decision D2

## Context

Drift compares the spec with `spec.lock.json`, the snapshot the plan was
made from, by comparing `ProductSpec.Hash()` on both. The v1 hash covered the
spec ID, version and title, feature IDs and descriptions, requirement IDs
and descriptions, and checks. It concatenated them without separators.

It left out feature and requirement **titles**, **priority** and
**`depends_on`**. A requirement captured with a title only (the common case)
could be rewritten by hand with no finding. M0's F3 showed `No drift
detected` after a title edit. When the hash did differ, the finding said only
"The Specification has changed", with no component.

Adding fields changes every project's hash. D2 asked how existing projects
should move over: re-lock silently on first run, or show the newly visible
differences until someone accepts them.

## Decision

1. **v2 covers every intent field, in an unambiguous encoding.** It covers
   the spec's ID, version and title; each feature's ID, title and
   description; and each requirement's ID, title, description, priority,
   `depends_on` (sorted: order carries no meaning) and check. They are
   JSON-encoded, then SHA-256. Goals, decisions, estimates and sources order
   or annotate work and stay out, as before.
2. **The hash names its version.** `Hash()` returns `v2:<hex>`. A stored
   hash, such as the `spec_hash` in a `drift.accepted` event, says which
   fields it covers. `spec.HashVersion` is the constant.
3. **Findings name what changed.** `spec.Diff(locked, current)` walks exactly
   the fields the hash covers. Drift reports one `spec/MISMATCH` finding per
   changed spec, feature or requirement. Each finding has the element in
   `component_id` and the fields with old and new values in the message:
   `Requirement 'bye' (feature greet) changed since the plan was last
   updated: title "bye.txt contains bye" → "bye.txt contains goodbye".` A
   feature added or removed with its requirements is one finding that lists
   them.
4. **Migration: explicit, not silent (D2).** No stored data needs rewriting.
   The lock is a full snapshot, and both hashes are recomputed when they are
   compared. A project whose lock matches its spec therefore sees nothing
   change; roady's own repository is one. Where the lock and the spec differ
   in a field only v2 covers, the difference is a real intent edit made
   outside roady that v1 could not see. Drift reports it like any other
   finding and adds "This edit was not detected before spec hash v2; it was
   made outside roady." (it compares `spec.HashV1` on both sides, the only
   remaining use of v1). The edit is adopted with `roady drift accept`,
   which is audited, or undone by restoring `spec.yaml`.

## Consequences

- F3 `hand-edit-title` and `drift-names-requirement` pass.
  `TestHashV2CoversEveryIntentField`, `TestHashV2SeparatesFields`,
  `TestHashV2IgnoresWhatIsNotIntent`, `TestDiffNamesTheChangedRequirement`,
  `TestIntentDriftNamesTheRequirement` and
  `TestTitleEditIsIntentDriftAndMarkedAsNewlyVisible` hold it.
- A CI job running `roady drift detect --fail-on medium` can fail once after
  the upgrade, on a hand edit nobody recorded. That is the point; the message
  says why it appears now.
- Issue IDs change from `intent-drift` to
  `intent-drift-<kind>-<id>`, one per element.

## Alternatives considered

- **Silent re-lock on first run.** Silently blesses whatever hand edits v1
  missed. That breaks "no silently rewritten intent", the invariant the fix
  exists for.
- **A stored hash version in the lock and a forced `roady spec lock` step.**
  It adds a migration command and a state nobody needs. The snapshot already
  holds everything needed to compare under v2.
