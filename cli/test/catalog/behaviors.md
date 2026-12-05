# Behaviors and the tests that pin them

What fernsicht promises beyond its flags and keys (cli/docs/cli.md,
docs/job-format.md, README.md), each with the tests that would fail if
it broke. `TestBehaviorsAreTested` checks that every named test exists.
A line that says `UNTESTED (reason)` is a known gap; the check report
lists those for a person to verify by hand before a release.

Format: `- behavior — TestA, TestB`

## Running a command

- Foreground run passes output through and mirrors the exit code — TestIntegration_StdoutPassthrough, TestIntegration_StderrPassthrough, TestIntegration_MirrorsArbitraryExit, TestIntegration_MirrorsFalseExit
- Every run is recorded as a job, foreground or detached — TestRunForegroundRecordsJob, TestRunDetachReturnsImmediately
- A detached job outlives the shell and session that started it — TestRunDetachSurvivesParentSession, TestMCPJobOutlivesServer
- A detached job that ends during start-up is still reported — TestRunDetachEndsInStartupWindow, TestRunDetachJSONEndsInStartupWindow
- The job number reaches the command in FERNSICHT_JOB — TestFernsichtJobEnvForeground, TestFernsichtJobEnvDetached, TestFernsichtJobEnvOverridesInherited
- Monitoring never breaks the job: an unusable store still runs the command — TestRunDigestUnrecorded, TestLsBriefUnusableStateDir, TestBrokenUserConfigDoesNotBreakRun
- --digest prints one bounded answer with the error lines — TestRunDigestFailure, TestRunDigestSuccess, TestRunDigestFlood, TestRunDigestInterrupted
- Ctrl-C cancels the job and exits 130 — TestRunDigestInterrupted, TestRunStopRequestCancels

## Progress detection

- tqdm-style bars are detected after two matching lines — TestParse_TqdmLocksAfterTwoMatches
- One-off lines that look like progress are not taken as a bar — TestParse_MakeStyleSingleShotIsRejected
- __fernsicht__ lines are parsed and never shown — TestParse_MagicLinesStrippedFromOutput, TestParse_MagicLinesAlwaysStripped, TestParse_MagicStrippedWithoutJobEnv
- An invalid __fernsicht__ line warns once and the job goes on — TestParse_InvalidMagicWarnsAndContinues, TestInvalidMagicWarnsOnce
- A fullscreen program turns detection off — TestParse_AltScreenDisablesAutoDetect
- Custom patterns from --pattern and the config — TestPhase4_CustomPatternFlag, TestPhase4_ConfigFileLoaded_PatternsApplied, TestPhase4_InvalidPatternRejectedAtStartup
- The Python helper emits progress only under fernsicht — test_supervised_emits_start_progress_end, test_unsupervised_writes_nothing_to_stdout

## Reading jobs

- ls lists running and new jobs first; --brief is a short agent view — TestLsShowsRunningAndNew, TestLsBriefLines, TestLsBriefRunningAndNewestFirst, TestLsBriefCap
- ls --mark-seen and --cwd — TestLsBriefMarkSeen, TestLsBriefCwdScope
- Reading never creates a store — TestLsBriefNoStateDirCreated, TestLsBriefMissingStateDir
- status prints the digest; --json has the documented fields — TestStatusPrintsDigest, TestStatusJSONHasSpecFields, TestLsJSONIsValid
- logs --tail, --grep and --errors — TestLogsTailGrepErrors, TestReadLogTailGrepAndFrom
- Error lines: built-in, --error-pattern and [jobs] error_patterns — TestSpotterMatchesBuiltins, TestSpotterExtraPattern, TestRunErrorPatternFlagAndConfig
- wait: until done, stalled, progress or a match, with its exit codes — TestWaitCLIMatchAndExitCodes, TestWaitCLIStalledJob, TestWaitCLIFailAfter95
- wait --timeout says the job is still running in one line — TestWaitTimeoutOneLine, TestWaitCLITimeoutAndFinished, TestWaitTimeoutFinishedJobNotStillRunning
- wait --any returns on the first job — TestWaitAnyReturnsOnTheFirstJob
- watch prints one line per milestone — TestWatchMilestones, TestWatchDefaultStepOffTerminal
- An unknown job answers at once with exit 64 — TestStatusUnknownJob, TestWaitCLIUnknown, TestStopUnknownJob, TestWatchUnknownAndFinished
- Job refs: number, name or last — TestResolveRefs

## Stuck or slow

- A quiet job with an idle CPU is stalled — TestAssessQuietAndIdleIsStalled, TestAssessStalledWithoutProgress
- A quiet job that keeps a CPU busy is not stalled — TestAssessQuietButBusyIsNotStalled, TestBusySilentJobIsNotStalled
- A bar stuck below 100% is stalled even when the CPU is busy — TestAssessStuckBarIsStalledEvenIfBusy, TestAssessStalledWithProgress
- An ended job is never stalled — TestAssessTerminalNeverStalled
- A dead supervisor makes the job lost — TestSupervisorKilledBecomesLost, TestAssessLostByDeadPID, TestAssessLostByHeartbeat
- A busy job silent past busy_silent_after gets one BUSY, SILENT warning and alert, never a stall — TestAssessBusySilentAfterItsWindow, TestRecorderBusySilentEventAndCallbackOnce, TestPlanBusySilentOnce, TestBusySilentWarningOnce, TestBriefLineBusySilent, TestDigestBusySilent

## Stopping

- stop ends a detached job and leaves a signed note — TestStopCancelsDetachedJob, TestStopReasonNote
- stop escalates to SIGKILL 10 seconds after SIGTERM — TestStopKillsAJobThatIgnoresTerm
- stop and lost detection on Windows — UNTESTED (CI on Windows runs detach and wait only; check by hand)

## The job store

- IDs are unique under concurrent starts and never reused after a prune — TestCreateConcurrentUniqueIDs, TestCreateNeverReusesAPrunedID
- Finished jobs are pruned after retention_days — TestPruneRemovesOnlyOldTerminalJobs
- output.log is capped, keeping head and recent tail — TestCapKeepsHeadAndRecentTail
- State dir precedence: flag, env, config, XDG — TestResolveStateDirPrecedence, TestResolveStateDirExpandsTilde
- A project config's relative state_dir works from every subfolder — TestProjectStateDirFromSubfolders, TestLoadStateDirRelativeToConfigFile, TestMCPProjectStateDirSeesItsJobs

## Job cards, notes and followers

- The card records who started the job, when, git and CPU/RAM — TestRunWritesCard, TestRunCardFromClaudeEnv, TestTreeUsageRSSGrows
- Goal, expect and when-done are bounded by [cards] — TestRunGoalTooLong, TestCardLimitsFromConfig, TestValidateLimits
- Only the starter edits the card — TestCardEditOwnerOnly
- Notes are signed, bounded and shown as information — TestNoteSignedAndLimited, TestNotesAppendAndCap, TestConcurrentNotes
- status, wait and ls show the goal and when-done — TestStatusShowsGoal, TestWaitShowsWhenDone, TestLsBriefShowsGoal
- A follower gets exactly one message, by command, codex or progress — TestFollowCommandRoute, TestFollowCodexRoute, TestFollowProgressRoute, TestEngineFiresOnce
- Following an ended job or a job that ends meanwhile is answered at once — TestFollowEndedJob, TestRegisterFollowerJobEndedMeanwhile
- unfollow and re-follow — TestUnfollow, TestEngineRefollowAfterDelivery
- A slow follower cannot hold the job — TestEngineWarnsNoAnswer, TestEngineParallelDelivery
- A slow git does not delay the start — TestSlowGitDoesNotDelayStart

## Alerts

- ntfy push on failure and stall, never with the job's output — TestNotifyFailureForced, TestStallAlert, TestMessageFailed
- Short successes are skipped (min_duration); long ones alert — TestNotifyShortSuccessSkipped, TestNotifyLongSuccess, TestPlanEndRules
- --no-notify silences configured alerts; --on-end still fires — TestNoNotifySilences, TestOnEnd
- Webhook gets the job_end payload; errors never show the URL path — TestWebhookJobEndPayload, TestSendErrorHidesURLPath
- ntfy errors never show the topic — TestNtfyErrorsHideTopic
- An alert command gets the job in FERNSICHT_* variables, not a shell string — TestCommandEnvNotShell
- Sending alerts is bounded in time — TestEndAlertBounded, TestDispatchConcurrentAndBounded
- notify setup, test and status — TestNotifyCmdSetupTestStatus, TestNotifySetupDesktop, TestNotifyCmdTestFailureExit1
- A real ntfy.sh push and a desktop popup arrive — UNTESTED (needs the owner's phone and desktop; part of the release checks)

## Agents

- A Codex session is woken when its job ends or stalls — TestWakeCodexOnEnd, TestWakeCodexOnStallThenEnd, TestWakeCodexHangIsBounded
- A real Codex session receives the wake message — UNTESTED (needs a live Codex session; owner's release check)
- MCP: eight tools run, read, wait, stop, card and note jobs — TestMCPJobLifecycle, TestMCPCardAndNote, TestMCPWaitTimeoutAndCancel
- MCP docs match the tools it serves — TestMCPDocsMatchTools
- An MCP job outlives the client — TestMCPJobOutlivesServer, TestMCPRunCompletesWhenClientLeaves
- agents snippet and install are idempotent and keep the rest of the file — TestAgentsInstall, TestInstallTwiceIsUpToDate, TestInstallReplacesOldBlockKeepsTheRest
- The Claude Code plugin files are valid — TestPluginFiles

## Install, update and housekeeping

- install.sh and install.ps1 install and refuse a bad checksum — test_install_sh_installs, test_install_sh_refuses_bad_checksum, test_install_ps1_installs, test_install_ps1_refuses_bad_checksum
- Wheels carry the binary for each platform and build repeatably — test_wheel_names_and_tags, test_builds_are_repeatable, test_installed_binary_runs
- update --check finds the newest stable release — TestUpdateCheckReportsNewerRelease
- doctor runs its four checks — TestPhase6_DoctorRunsTheFourChecks, TestDefaultChecksAreTheFour
- Completion scripts for four shells list every command — TestPhase6_CompletionEachShell, TestPhase6_CompletionIncludesJobCommands
- version shows the build's version and commit — TestVersionFromBuildInfo
- Docs never mention removed commands or flags — TestDocsHaveNoRemovedSurface, TestPhase6_RemovedCommandsAndFlags
