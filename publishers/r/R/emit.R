# The __fernsicht__ line protocol, shared by blick() and the manual
# helpers. Lines go to stdout only when FERNSICHT_JOB is set, i.e. when
# `fernsicht run` supervises this R process; the supervisor strips them
# from the output and records the progress.

.state <- new.env(parent = emptyenv())
.state$last_tick <- -Inf

supervised <- function() nzchar(Sys.getenv("FERNSICHT_JOB"))

# Minimum seconds between progress lines (option for tests and tuning).
emit_interval <- function() getOption("fernsicht.emit_interval", 0.5)

json_string <- function(x) {
  x <- enc2utf8(as.character(x))
  x <- gsub("\\", "\\\\", x, fixed = TRUE)
  x <- gsub("\"", "\\\"", x, fixed = TRUE)
  x <- gsub("\n", "\\n", x, fixed = TRUE)
  x <- gsub("\r", "\\r", x, fixed = TRUE)
  x <- gsub("\t", "\\t", x, fixed = TRUE)
  # Any other control character as \u00XX.
  chars <- strsplit(x, "", fixed = TRUE)[[1]]
  ctrl <- vapply(chars, function(ch) utf8ToInt(ch) < 32L, logical(1))
  chars[ctrl] <- sprintf("\\u%04x", vapply(chars[ctrl], utf8ToInt, integer(1)))
  paste0("\"", paste(chars, collapse = ""), "\"")
}

json_int <- function(x) sprintf("%.0f", x)

emit <- function(fields) {
  cat("__fernsicht__ {", paste(fields, collapse = ","), "}\n", sep = "")
  flush(stdout())
}

emit_start <- function(label) {
  emit(c("\"event\":\"start\"", paste0("\"label\":", json_string(label))))
}

emit_end <- function() emit("\"event\":\"end\"")

emit_progress <- function(n, total, unit) {
  fields <- character()
  if (!is.null(total)) {
    n <- min(n, total)
    fields <- c(paste0("\"n\":", json_int(n)), paste0("\"total\":", json_int(total)))
  } else {
    fields <- paste0("\"n\":", json_int(n))
  }
  emit(c(fields, paste0("\"unit\":", json_string(unit))))
}
