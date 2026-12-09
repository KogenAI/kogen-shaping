Feature: Wrong-implementation trials run in parallel
  This feature runs the controls check of Shape on a calculator candidate with a correct implementation and four wrong implementations, in a process allowed a given number of CPUs. Every acceptance command of the fixture logs when its trial starts and ends.

  Scenario: A maintainer runs controls with four wrong implementations that each take 2 s, on a process allowed 4 CPUs
    When shape-wrong-impl-trials-run-in-parallel: Shape runs the controls of four wrong implementations that each take 2 s on a process allowed 4 CPUs
    Then shape-wrong-impl-trials-run-in-parallel: the four trials finished in less than the sum of their own run times

  Scenario: A maintainer runs controls whose shared deadline passes during a batch
    When shape-wrong-impl-trials-run-in-parallel: Shape runs controls whose shared deadline passes during a batch of four wrong implementations on a process allowed 4 CPUs
    Then shape-wrong-impl-trials-run-in-parallel: Shape reports the controls time cap

  Scenario: A maintainer runs controls that exceed the time cap on a process allowed 4 CPUs
    When shape-wrong-impl-trials-run-in-parallel: Shape runs controls whose shared deadline passes during a batch of four wrong implementations on a process allowed 4 CPUs
    Then shape-wrong-impl-trials-run-in-parallel: the time cap message has no average seconds per run

  Scenario: A maintainer runs the same controls on a process allowed 1 CPU
    When shape-wrong-impl-trials-run-in-parallel: Shape runs the controls of four wrong implementations that each take 2 s on a process allowed 1 CPU
    Then shape-wrong-impl-trials-run-in-parallel: the trials ran one after another in order
