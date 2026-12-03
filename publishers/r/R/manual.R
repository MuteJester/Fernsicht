#' Report progress by hand
#'
#' Lower-level helpers for code that is not a single `lapply()`-style
#' loop. Under `fernsicht run` they print `__fernsicht__` lines that the
#' supervisor records; anywhere else they do nothing.
#'
#' @param label Task label shown by `fernsicht status`.
#' @param n Items completed so far (a whole number, 0 or more).
#' @param total Total items, or `NULL` when unknown.
#' @param unit Unit name, e.g. `"row"` or `"epoch"`.
#' @return `NULL`, invisibly.
#' @examples
#' start_task("Loading")
#' for (i in 1:10) tick(i, 10, unit = "file")
#' end_task()
#' @name manual
NULL

#' @rdname manual
#' @export
start_task <- function(label) {
  if (supervised()) emit_start(label)
  .state$last_tick <- -Inf
  invisible(NULL)
}

#' @rdname manual
#' @export
tick <- function(n, total = NULL, unit = "it") {
  if (!is.numeric(n) || length(n) != 1L || is.na(n) || n < 0) {
    stop("tick(): `n` must be a single number >= 0", call. = FALSE)
  }
  if (!is.null(total) &&
      (!is.numeric(total) || length(total) != 1L || is.na(total) || total <= 0)) {
    stop("tick(): `total` must be NULL or a single number > 0", call. = FALSE)
  }
  if (!supervised()) return(invisible(NULL))
  now <- as.numeric(Sys.time())
  done <- !is.null(total) && n >= total
  if (done || now - .state$last_tick >= emit_interval()) {
    .state$last_tick <- now
    emit_progress(n, total, unit)
  }
  invisible(NULL)
}

#' @rdname manual
#' @export
end_task <- function() {
  if (supervised()) emit_end()
  invisible(NULL)
}
