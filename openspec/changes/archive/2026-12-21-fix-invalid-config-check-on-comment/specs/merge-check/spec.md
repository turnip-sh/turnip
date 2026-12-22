## RENAMED Requirements

- FROM: `### Requirement: Whole-commit facts from the automatic plan`
- TO: `### Requirement: Whole-commit facts`

## MODIFIED Requirements

### Requirement: Whole-commit facts
When a read of a commit's configuration finds it invalid, on the automatic path or on the comment path, the Server SHALL mark the commit's record as having an invalid configuration. The automatic plan SHALL also mark it when it fails to fetch the configuration for any reason other than the file being absent. On the comment path, a failed fetch or an absent file SHALL leave the record's configuration state as it was. A comment reads the configuration of the pull request's head commit and marks that commit's record; a comment that does not read the configuration, because its commands are all `unlock` or it was refused before the read, SHALL change none of these facts. Nor SHALL a mutating command's read of the configuration at the commit its plan ran at (see the `configuration` capability): a failure there refuses that command's Project instead.

When a read on either path finds the configuration valid on a commit whose record is marked invalid, the Server SHALL clear the mark, so the record's configuration state is what the latest read at that commit found. A valid read on a commit whose record is not marked SHALL change nothing.

When the automatic plan matches no Project, the Server SHALL mark the record as having nothing affected.

Each mark, and each clearing of one, SHALL be published at once (see "When the check is published"). A failure recording or publishing one SHALL only be logged, and the comment or reply SHALL be posted regardless.

#### Scenario: An invalid configuration on push
- **WHEN** a push carries a `turnip.yaml` that fails validation
- **THEN** the `turnip` check fails with the title `invalid turnip.yaml`

#### Scenario: The configuration cannot be fetched
- **WHEN** the automatic plan's configuration fetch fails with a GitHub API error
- **THEN** the `turnip` check also fails with the title `invalid turnip.yaml`

#### Scenario: An invalid configuration found by a comment
- **WHEN** `/turnip diff` is commented on a draft pull request whose `turnip.yaml` is invalid, so the automatic plan never read it
- **THEN** the configuration error is replied and the `turnip` check fails with the title `invalid turnip.yaml`

#### Scenario: A comment finds an applied commit's configuration invalid
- **WHEN** `web` was applied and the check succeeded, `TURNIP_ALLOWED_IMAGES` has since stopped allowing the image `web` names, and `/turnip diff` is commented on the same commit
- **THEN** the check fails with the title `invalid turnip.yaml`, since the verdict reads the mark before any Outcome

#### Scenario: A comment's fetch fails
- **WHEN** the check reads `1/1 projects up to date` and a comment's configuration fetch fails with a GitHub API error
- **THEN** the fetch failure is replied and the check still reads `1/1 projects up to date`

#### Scenario: A comment finds no configuration
- **WHEN** `/turnip diff` is commented on a pull request whose head commit has no configuration at either path
- **THEN** the missing-configuration warning is replied and no `turnip` check is created

#### Scenario: A comment that does not read the configuration
- **WHEN** only `/turnip unlock` is commented on a pull request whose `turnip.yaml` is invalid
- **THEN** the record is not marked and the `turnip` check is left as it was

#### Scenario: An apply reads its plan's commit
- **WHEN** `web` was planned at commit A, a push made commit B the head, and `/turnip apply web` finds commit A's `turnip.yaml` invalid
- **THEN** the apply is refused for `web`, and commit A's record is not marked

#### Scenario: A later comment clears the mark
- **WHEN** the automatic plan's fetch failed with a GitHub API error, so the check failed with the title `invalid turnip.yaml`, and `/turnip diff` is then commented on the same commit and reads a valid configuration
- **THEN** the mark is cleared and the check is in progress with the title `no projects planned yet` while `web`'s plan runs
- **AND** once `web`'s plan finds changes, the check is in progress with the title `0/1 projects up to date`

#### Scenario: The automatic plan clears a comment's mark
- **WHEN** a comment on a draft pull request marked its commit invalid because `TURNIP_ALLOWED_IMAGES` did not allow the image `web` names, the setting has since been changed to allow it, and the pull request is then marked ready for review
- **THEN** the automatic plan's read clears the mark, and the check no longer reads `invalid turnip.yaml`

#### Scenario: A valid read on an unmarked commit
- **WHEN** `/turnip diff` reads a valid configuration on a commit that has no `turnip` check
- **THEN** the read itself creates no check

### Requirement: The verdict
The verdict SHALL be computed from the whole record, in this order of precedence, the first matching row winning:

| Condition | Status, conclusion | Title |
|---|---|---|
| the configuration is invalid | completed, `failure` | `invalid turnip.yaml` |
| nothing affected and no Project in the record | completed, `skipped` | `no projects affected` |
| no Project in the record | in progress | `no projects planned yet` |
| any Project refused | completed, `failure` | `not permitted: <first refused project> sets <setting>`, plus `, and <n> more` when others were refused |
| any Project apply failed | completed, `failure` | `<done>/<total> projects up to date, <failed> failed` |
| every Project done (applied, or nothing to apply) | completed, `success` | `<done>/<total> projects up to date` |
| otherwise | in progress | `<done>/<total> projects up to date` |

The summary SHALL list every Project in the record, sorted by name, one line each, as ``- `<project>`: <summary text> (`turnip/<operation>/<project>`)`` using the Outcome's summary text. For an invalid configuration the summary SHALL read `The turnip configuration on this commit is invalid, so nothing could be planned. The pull request comment has the details.`; for nothing affected, `No project's files changed in this pull request, so there is nothing to plan or apply.`; for no Project in the record, `No project has been planned on this commit yet.`. A failure SHALL mean only something the author can fix by changing the pull request; a plan awaiting apply, a lock wait or a failed plan SHALL NOT make the check fail.

#### Scenario: All applied
- **WHEN** `web` and `api` were both applied on the head commit
- **THEN** the check succeeds with the title `2/2 projects up to date`

#### Scenario: One apply failed
- **WHEN** of three Projects two were applied and one's apply failed
- **THEN** the check fails with the title `2/3 projects up to date, 1 failed`

#### Scenario: A plan that found nothing for a tool that acts without changes
- **WHEN** a Helmfile Project's plan finds no changes
- **THEN** it is awaiting apply, not done, since `sync` can still act

#### Scenario: A refused setting outranks a failed apply
- **WHEN** one Project was refused for `runner.serviceAccount` and another's apply failed
- **THEN** the title is `not permitted: <project> sets runner.serviceAccount`

#### Scenario: No Project recorded yet
- **WHEN** a commit's `turnip` check was published, its invalid-configuration mark has since been cleared, and the record holds no Project
- **THEN** the check is in progress with the title `no projects planned yet`
