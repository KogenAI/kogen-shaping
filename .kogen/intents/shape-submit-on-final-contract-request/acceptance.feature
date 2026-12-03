Feature: Native contract review submits on its final permitted request
  This feature drives native Shape's contract review through the shape package's scripted provider
  fixture. The review keeps its bound of 8 model requests per conversation.

  Scenario: The final contract request offers only the submit tool
    Given shape-submit-on-final-contract-request: a scratch copy of the shape package
    When shape-submit-on-final-contract-request: the scratch Go test "TestFinalContractRequestSubmitsVerdict" runs
    Then shape-submit-on-final-contract-request: that test passes

  Scenario: A read request on the final contract request leaves the review incomplete without reading
    Given shape-submit-on-final-contract-request: a scratch copy of the shape package
    When shape-submit-on-final-contract-request: the scratch Go test "TestFinalContractRequestReadLeavesReviewIncomplete" runs
    Then shape-submit-on-final-contract-request: that test passes

  Scenario: The final confirmation request offers only the confirmation submit tool
    Given shape-submit-on-final-contract-request: a scratch copy of the shape package
    When shape-submit-on-final-contract-request: the scratch Go test "TestFinalConfirmationRequestSubmitsVerdict" runs
    Then shape-submit-on-final-contract-request: that test passes

  Scenario: A read request on the final confirmation request leaves the review incomplete without reading
    Given shape-submit-on-final-contract-request: a scratch copy of the shape package
    When shape-submit-on-final-contract-request: the scratch Go test "TestFinalConfirmationRequestReadLeavesReviewIncomplete" runs
    Then shape-submit-on-final-contract-request: that test passes
