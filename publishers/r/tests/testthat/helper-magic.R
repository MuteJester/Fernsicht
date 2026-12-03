# Parse the __fernsicht__ lines a block of code prints to stdout.
magic_lines <- function(expr) {
  out <- utils::capture.output({
    force(expr)
    invisible(NULL)
  })
  out <- out[nzchar(out)]
  stopifnot(all(startsWith(out, "__fernsicht__ ")))
  lapply(sub("^__fernsicht__ ", "", out), jsonlite::fromJSON)
}

local_supervised <- function(env = parent.frame()) {
  withr::local_envvar(FERNSICHT_JOB = "j1", .local_envir = env)
  # No throttling inside tests unless a test sets it back.
  withr::local_options(fernsicht.emit_interval = 0, .local_envir = env)
}

local_unsupervised <- function(env = parent.frame()) {
  withr::local_envvar(FERNSICHT_JOB = NA, .local_envir = env)
}
