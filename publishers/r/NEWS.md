## fernsicht 0.2.0

* The package is now a thin progress reporter for the local `fernsicht`
  supervisor. Under `fernsicht run` (`FERNSICHT_JOB` set), `blick()` and
  the new `tick(n, total)`, `start_task(label)` and `end_task()` print
  `__fernsicht__` lines to stdout; elsewhere nothing reaches stdout.
* Removed: the WebRTC bridge binary and its download, sessions
  (`session()`, `with_session()`, `close_session()`), `viewer_url()`,
  `viewers()` and `diagnostics()`. The package has no dependencies.

<!--
Template for a new release stanza:

## fernsicht 0.1.0

### New features
- One-line bullet.

### Bug fixes
- —

### Breaking changes
- —
-->
