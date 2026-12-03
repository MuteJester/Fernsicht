---
description: Run, wait on and check long-running commands (training, pipelines, builds, big test suites, downloads) with fernsicht. Use when a command may take more than about 2 minutes, must outlive this session, or when a job from an earlier session needs checking.
---

# Long-running commands with fernsicht

`fernsicht` runs a command as a recorded job. The job keeps running if this session ends; fernsicht tracks its progress, ETA and stalls, and answers in a few lines instead of the full log. If `fernsicht --version` fails, tell the user it is not installed (`go install github.com/MuteJester/fernsicht/cli/cmd/fernsicht@main`).

## Start

```
fernsicht run -d --name train -- python train.py --epochs 50
```

Use a short name; it refers to the newest job with that name. Progress from tqdm, `[n/N]`, `Epoch n/N`, `N of M` and percent lines is detected automatically.

## Wait: never poll

Never poll with `sleep`, `tail` or repeated `status` calls. Instead:

- Best: run `fernsicht wait train` as a background command. You are notified when it exits and can keep working meanwhile.
- In the foreground, keep it under the Bash tool's limit (2 minutes unless you raise it): `fernsicht wait train --timeout 100s`, and call it again on exit 4.
- `wait` prints a short digest. Exit codes: 0 succeeded, 1 failed, 2 canceled or lost, 3 stalled, 4 still running at the timeout (default 9m), 5 the `--until` condition matched.
- With the Monitor tool, `fernsicht watch train` prints only milestones (every 10% of progress, stall, error lines, the outcome) and exits when the job ends.
- Other conditions: `--until progress:0.5`, `--until match:REGEX`, `--until done` (ignore stalls). Several jobs: `--any` or `--all`.

## Check

- `fernsicht ls`: every recent job with state, progress, ETA and age.
- `fernsicht status train`: the digest, with spotted error lines.
- `fernsicht logs train --errors`, `--tail 50` or `--grep REGEX`. Never print the whole log.
- `fernsicht stop train` stops it.
- Add `--json` to `ls`, `status` or `wait` for structured output.

## When it ends

- Failed (1): read the error lines in the digest, then `fernsicht logs train --errors`; fix the cause and rerun under the same name.
- Stalled (3): it is still running but stopped progressing. Look at `fernsicht logs train --tail 50`, then keep waiting with `--until done` or stop it.
- Lost (2 with state `lost`): the supervisor died, for example on a reboot. Rerun it.

At session start you may see a list of running jobs and finished jobs nobody has reported yet. Follow up with `fernsicht status <id>` before starting the same work again.
