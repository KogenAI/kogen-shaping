Feature: Bind a staged evidence manifest to native Shape
  This feature adds an optional verified evidence manifest to the Shape component and the
  standalone command. The checks use a synthetic bundle, a scripted provider and a scripted
  executor, with no network and no model.

  Scenario: The first native context names the bound manifest and its files without their bytes
    Then shape-bind-evidence-manifest: "the first native context names the manifest digest and labels it non-authoritative" is observed as "first-context/names_manifest"
    And shape-bind-evidence-manifest: "the first native context names the listed files with their digests" is observed as "first-context/names_files"
    And shape-bind-evidence-manifest: "the first native context carries no file bytes" is observed as "first-context/no_bodies"
    And shape-bind-evidence-manifest: "the first native context names no hidden judge and no undeclared file" is observed as "first-context/no_undeclared_name"
    And shape-bind-evidence-manifest: "the original request bytes are stored unchanged" is observed as "first-context/request_unchanged"

  Scenario: A scoped read returns the staged bytes and records their bound identity
    Then shape-bind-evidence-manifest: "a read of a listed file returns exactly the bytes an ordinary read returns" is observed as "scoped-read/exact_bytes"
    And shape-bind-evidence-manifest: "the verified manifest, request and checkout identities are captured in the receipts" is observed as "scoped-read/identity_event"
    And shape-bind-evidence-manifest: "an adjacent hidden judge is never served" is observed as "scoped-read/no_judge"
    And shape-bind-evidence-manifest: "an undeclared file is never served" is observed as "scoped-read/no_undeclared"
    And shape-bind-evidence-manifest: "the bundle directory is never listed or searched" is observed as "scoped-read/not_enumerated"
    And shape-bind-evidence-manifest: "a file outside the bundle is never served" is observed as "scoped-read/no_outside"
    And shape-bind-evidence-manifest: "receipts carry no artifact bytes" is observed as "scoped-read/receipts_no_bytes"
    And shape-bind-evidence-manifest: "HEAD, index and product diff stay unchanged" is observed as "scoped-read/checkout_unchanged"

  Scenario: The first external context names the bound manifest and its files without their bytes
    Then shape-bind-evidence-manifest: "the first external context names the manifest digest and labels it non-authoritative" is observed as "external-first-context/names_manifest"
    And shape-bind-evidence-manifest: "the first external context names the listed files" is observed as "external-first-context/names_files"
    And shape-bind-evidence-manifest: "the first external context carries no file bytes" is observed as "external-first-context/no_bodies"
    And shape-bind-evidence-manifest: "the first external context names no hidden judge" is observed as "external-first-context/no_judge"

  Scenario: Bad attachments are refused with typed actionable errors before inference
    Then shape-bind-evidence-manifest: "a wrong manifest digest is refused" is observed as "refusals/wrong-digest"
    And shape-bind-evidence-manifest: "a listed file that is missing is refused" is observed as "refusals/missing-file"
    And shape-bind-evidence-manifest: "a listed file with a different digest is refused" is observed as "refusals/file-digest"
    And shape-bind-evidence-manifest: "a path escaping the bundle is refused" is observed as "refusals/escape"
    And shape-bind-evidence-manifest: "an absolute path is refused" is observed as "refusals/absolute"
    And shape-bind-evidence-manifest: "a link to a file outside the bundle is refused" is observed as "refusals/link"
    And shape-bind-evidence-manifest: "a malformed manifest is refused" is observed as "refusals/malformed"
    And shape-bind-evidence-manifest: "a malformed manifest entry is refused" is observed as "refusals/malformed-entry"
    And shape-bind-evidence-manifest: "an oversized listed file is refused" is observed as "refusals/oversized-file"
    And shape-bind-evidence-manifest: "an oversized manifest is refused" is observed as "refusals/oversized-manifest"

  Scenario: A change after preflight is refused on a native read and never served
    Then shape-bind-evidence-manifest: "a read after the listed file changed is refused with an evidence reason" is observed as "drift/refused"
    And shape-bind-evidence-manifest: "the changed bytes are never sent to the model" is observed as "drift/no_new_bytes"
    And shape-bind-evidence-manifest: "the original bytes are not served after custody drift" is observed as "drift/no_old_bytes"

  Scenario: A change during an external round ends the run with an evidence refusal
    Then shape-bind-evidence-manifest: "a listed file changed during an external round refuses the run with an evidence reason" is observed as "external-drift/refused"
    And shape-bind-evidence-manifest: "nothing is published from a round that ran after custody drift" is observed as "external-drift/nothing_published"

  Scenario: A saved question continuation keeps the same manifest and refuses a missing, other or changed one
    Then shape-bind-evidence-manifest: "the questions are saved with the original request unchanged" is observed as "continuation/saved_questions"
    And shape-bind-evidence-manifest: "a continuation without the manifest is refused before a model call" is observed as "continuation/manifest_omitted"
    And shape-bind-evidence-manifest: "a continuation with another manifest is refused before a model call" is observed as "continuation/other_manifest"
    And shape-bind-evidence-manifest: "a continuation whose attachment is gone is refused before a model call" is observed as "continuation/attachment_gone"
    And shape-bind-evidence-manifest: "a continuation with the same manifest resumes with the same identity" is observed as "continuation/same_manifest"
    And shape-bind-evidence-manifest: "the original request is unchanged after the continuation" is observed as "continuation/request_unchanged"

  Scenario: A run without a manifest behaves as before
    Then shape-bind-evidence-manifest: "a run without a manifest reaches the model" is observed as "no-manifest/ran"
    And shape-bind-evidence-manifest: "a run without a manifest has no evidence context" is observed as "no-manifest/no_context"
    And shape-bind-evidence-manifest: "a run without a manifest records no evidence identity" is observed as "no-manifest/no_event"
    And shape-bind-evidence-manifest: "a run without a manifest keeps its stored request" is observed as "no-manifest/request_kept"

  Scenario: The standalone command binds the manifest by flags and refuses bad input before inference
    Then shape-bind-evidence-manifest: "a manifest flag without a digest flag is a usage error" is observed as "cli/manifest-without-digest"
    And shape-bind-evidence-manifest: "a digest flag without a manifest flag is a usage error" is observed as "cli/digest-without-manifest"
    And shape-bind-evidence-manifest: "a malformed digest is a usage error" is observed as "cli/malformed-digest"
    And shape-bind-evidence-manifest: "a wrong digest is refused with exit 1 and a typed error" is observed as "cli/wrong-digest"
    And shape-bind-evidence-manifest: "a missing listed file is refused naming the file" is observed as "cli/missing-file"
    And shape-bind-evidence-manifest: "every command run prints exactly one JSON line" is observed as "cli/one-json-line"
