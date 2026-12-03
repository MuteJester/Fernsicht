#' Apply a function over items with progress fernsicht can see
#'
#' A drop-in for [base::lapply()]. Under `fernsicht run` (the `FERNSICHT_JOB`
#' environment variable is set) it prints `__fernsicht__` progress lines
#' that the supervisor strips from the output and records, at most two a
#' second. Anywhere else it shows a text progress bar on stderr in
#' interactive sessions and is silent otherwise.
#'
#' @param items A vector or list.
#' @param fun A function applied to each element.
#' @param label Task label shown by `fernsicht status`. Defaults to
#'   `"fernsicht"`.
#' @param unit Unit name, e.g. `"sample"`.
#' @return The same list `lapply(items, fun)` returns.
#' @examples
#' squares <- blick(1:10, function(i) i^2, label = "Squares")
#' @export
blick <- function(items, fun, label = NULL, unit = "it") {
  fun <- match.fun(fun)
  total <- length(items)
  if (total == 0L) return(list())
  if (!supervised()) {
    if (!interactive()) return(lapply(items, fun))
    pb <- utils::txtProgressBar(max = total, style = 3, file = stderr())
    on.exit(close(pb), add = TRUE)
    return(lapply(seq_len(total), function(i) {
      res <- fun(items[[i]])
      utils::setTxtProgressBar(pb, i)
      res
    }) |> stats::setNames(names(items)))
  }

  emit_start(if (is.null(label)) "fernsicht" else label)
  on.exit(emit_end(), add = TRUE)
  out <- vector("list", total)
  last <- -Inf
  reported <- NA
  for (i in seq_len(total)) {
    out[i] <- list(fun(items[[i]]))
    now <- as.numeric(Sys.time())
    if (now - last >= emit_interval()) {
      last <- now
      reported <- i
      emit_progress(i, total, unit)
    }
  }
  if (!identical(reported, total)) emit_progress(total, total, unit)
  names(out) <- names(items)
  out
}
