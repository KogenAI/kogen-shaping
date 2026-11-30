module revision {
  var version: int
  var approval: int
  var checkpoint: int
  var outstanding: bool
  var answered: bool
  var calls: int
  var answerApplications: int
  var builds: int

  action init = all {
    version' = 1, approval' = 1, checkpoint' = 1, outstanding' = false,
    answered' = false, calls' = 0, answerApplications' = 0, builds' = 0,
  }

  action step = {
    nondet op = 0.to(7).oneOf()
    nondet expected = 1.to(6).oneOf()
    nondet custody = Bool.oneOf()
    nondet ready = Bool.oneOf()
    val publishing = op == 0 and ready and expected == version and not(outstanding)
    val continuing = op == 1 and custody and not(answered)
    val build = op == 3 and approval == version and not(outstanding)
    all {
      version' = if (publishing) version + 1 else version,
      approval' = if (publishing) 0 else if (op == 2 and expected == version) version else approval,
      checkpoint' = if (continuing) checkpoint + 1 else checkpoint,
      outstanding' = if (build) true else if (op == 4) false else outstanding,
      answered' = (answered or continuing),
      calls' = if (continuing) calls + 1 else calls,
      answerApplications' = if (continuing) answerApplications + 1 else answerApplications,
      builds' = if (build) builds + 1 else builds,
    }
  }

  val ExactApproval = approval == 0 or approval == version
  val AnswerOnce = calls == answerApplications and answerApplications <= 1 and checkpoint == answerApplications + 1
}
