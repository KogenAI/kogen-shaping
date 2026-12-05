module staticReuse {
  var state: { passes: Set[int], eligible: bool, key: int, prior: Set[int],
    hits: Set[int], selected: Set[int], copy: bool, setup: bool }

  action init = state' = { passes: Set(), eligible: false, key: 0, prior: Set(),
    hits: Set(), selected: Set(), copy: false, setup: false }

  // Model one reusable check and an optional second selected check that misses.
  // The key encodes name, command, digest and version independently.
  action step = all {
    nondet reset = Set(false, true).oneOf()
    nondet name = Set(0, 1).oneOf()
    nondet command = Set(0, 1).oneOf()
    nondet digest = Set(0, 1).oneOf()
    nondet version = Set(0, 1).oneOf()
    nondet recognized = Set(false, true).oneOf()
    nondet known = Set(false, true).oneOf()
    nondet passes = Set(false, true).oneOf()
    nondet otherMiss = Set(false, true).oneOf()
    val key = 8 * name + 4 * command + 2 * digest + version
    val prior = if (reset) Set() else state.passes
    val eligible = recognized and known
    val hit = eligible and prior.contains(key)
    val hits = if (hit) Set(1) else Set()
    val selected = if (otherMiss) Set(1, 2) else Set(1)
    val needWork = hits != selected
    val additions = if (not(hit) and eligible and passes) Set(key) else Set()
    state' = { passes: prior.union(additions), eligible: eligible, key: key,
      prior: prior, hits: hits, selected: selected, copy: needWork, setup: needWork }
  }

  val SafeHits = state.hits.contains(1) == (state.eligible and state.prior.contains(state.key))
  val SkipAllHits = (state.hits == state.selected) == (not(state.copy) and not(state.setup))
}
