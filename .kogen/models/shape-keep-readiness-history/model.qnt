module readinessHistory {
  // List position is a fresh observation identity; values stand for exact bytes.
  var history: List[int]
  var prior: List[int]
  var current: int
  var gateBytes: int
  var refusals: List[{ id: int, bytes: int }]

  action init = all {
    history' = [], prior' = [], current' = -1, gateBytes' = -1, refusals' = [],
  }
  action observe(bytes: int): bool = all {
    prior' = history,
    history' = history.append(bytes),
    current' = history.length(),
    gateBytes' = bytes,
    refusals' = refusals,
  }
  action refuse = all {
    current >= 0,
    prior' = history, history' = history,
    refusals' = refusals.append({ id: current, bytes: gateBytes }),
    current' = -1, gateBytes' = -1,
  }
  action acknowledge = all {
    current >= 0,
    prior' = history, history' = history,
    current' = current, gateBytes' = gateBytes, refusals' = refusals,
  }
  action step = any { observe(10), observe(11), refuse, acknowledge }
  val OlderBytesRemain = history.length() >= prior.length() and history.slice(0, prior.length()) == prior
  val RefusalStaysBound = refusals.foldl(true, (ok, ref) => ok and history[ref.id] == ref.bytes)
  val CurrentMatchesGate = if (current < 0) gateBytes == -1 else current == history.length() - 1 and history[current] == gateBytes
}
