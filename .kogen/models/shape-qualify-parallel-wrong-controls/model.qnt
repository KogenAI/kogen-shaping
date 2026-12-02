module qualification {
  var ref: str
  var running: Set[int]
  var complete: Set[int]
  var missing: Set[int]
  var width: int
  var expired: bool
  val arms = Set(1, 2)
  action init = all { ref' = "pending", running' = Set(), complete' = Set(), missing' = Set(), width' = 1, expired' = false }
  action step = any {
    all { ref == "pending", nondet verdict = Set("failed", "passed").oneOf(); ref' = verdict, nondet n = Set(1, 2).oneOf(); width' = n, running'=running, complete'=complete, missing'=missing, expired'=expired },
    all { ref == "passed", not(expired), running.size() < width, nondet a = arms.exclude(running.union(complete)).oneOf(); running'=running.union(Set(a)), complete'=complete, missing'=missing, ref'=ref, width'=width, expired'=expired },
    all { nondet a = running.oneOf(); all { running'=running.exclude(Set(a)), complete'=complete.union(Set(a)) }, missing'=missing, ref'=ref, width'=width, expired'=expired },
    all { expired'=true, missing'=missing.union(running), running'=Set(), complete'=complete, ref'=ref, width'=width }
  }
  val Safe = and { running.size() <= width, ref == "passed" or running.union(complete).union(missing).size() == 0, not(expired) or running.size()==0, complete.intersect(missing).size()==0 }
}
