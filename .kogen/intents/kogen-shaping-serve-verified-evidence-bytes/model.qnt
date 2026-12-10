module evidence {
  // Abstract identity and bytes independently: replacing a file may leave its
  // digest unchanged. Verification captures a buffer, not a future path read.
  var pathIdentity: int
  var pathBytes: int
  var openedIdentity: int
  var buffer: int
  var checked: bool
  var result: int

  action init = all {
    pathIdentity' = 0, pathBytes' = 0,
    openedIdentity' = -1, buffer' = -1,
    checked' = false, result' = -1,
  }
  action swap = {
    nondet nextBytes = Set(0, 1).oneOf()
    all {
      pathIdentity' = 1, pathBytes' = nextBytes,
      openedIdentity' = openedIdentity, buffer' = buffer,
      checked' = checked, result' = result,
    }
  }
  action open = all {
    openedIdentity' = pathIdentity, buffer' = pathBytes,
    pathIdentity' = pathIdentity, pathBytes' = pathBytes,
    checked' = false, result' = -1,
  }
  action verify = all {
    openedIdentity >= 0,
    checked' = (openedIdentity == 0 and buffer == 0),
    pathIdentity' = pathIdentity, pathBytes' = pathBytes,
    openedIdentity' = openedIdentity, buffer' = buffer,
    result' = result,
  }
  action serve = all {
    checked, result' = buffer,
    pathIdentity' = pathIdentity, pathBytes' = pathBytes,
    openedIdentity' = openedIdentity, buffer' = buffer,
    checked' = checked,
  }
  action refuse = all {
    not(checked), result' = -1,
    pathIdentity' = pathIdentity, pathBytes' = pathBytes,
    openedIdentity' = openedIdentity, buffer' = buffer,
    checked' = checked,
  }
  action step = any { swap, open, verify, serve, refuse }
  val VerifiedBytesOnly = result == -1 or result == 0
  val BoundIdentityOnly = result == -1 or openedIdentity == 0
}
