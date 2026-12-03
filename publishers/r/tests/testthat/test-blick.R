test_that("supervised blick emits start, progress and end", {
  local_supervised()
  res <- NULL
  ev <- magic_lines(res <- blick(1:3, function(i) i * 2, label = "Train"))
  expect_equal(res, list(2, 4, 6))
  expect_equal(ev[[1]], list(event = "start", label = "Train"))
  expect_equal(ev[[length(ev)]], list(event = "end"))
  expect_equal(ev[[length(ev) - 1]], list(n = 3, total = 3, unit = "it"))
})

test_that("default label is fernsicht", {
  local_supervised()
  ev <- magic_lines(blick(1:2, identity))
  expect_equal(ev[[1]]$label, "fernsicht")
})

test_that("unsupervised blick writes nothing to stdout", {
  local_unsupervised()
  out <- utils::capture.output(res <- blick(1:50, identity))
  expect_identical(out, character())
  expect_equal(res, as.list(1:50))
})

test_that("an error in fun still emits end and propagates", {
  local_supervised()
  out <- utils::capture.output(
    expect_error(blick(1:5, function(i) if (i == 2) stop("boom") else i), "boom")
  )
  last <- jsonlite::fromJSON(sub("^__fernsicht__ ", "", out[length(out)]))
  expect_equal(last, list(event = "end"))
})

test_that("labels are JSON-escaped onto one line", {
  local_supervised()
  label <- "a \"b\"\nc\\\td"
  out <- utils::capture.output(invisible(blick(1, identity, label = label)))
  expect_equal(jsonlite::fromJSON(sub("^__fernsicht__ ", "", out[[1]]))$label, label)
  expect_length(out, 3)
})

test_that("blick on empty input returns an empty list", {
  local_supervised()
  out <- utils::capture.output(res <- blick(list(), identity))
  expect_identical(res, list())
})

test_that("the throttle bounds progress lines", {
  local_supervised()
  withr::local_options(fernsicht.emit_interval = 0.5)
  ev <- magic_lines(blick(seq_len(20000), identity))
  progress <- Filter(function(e) is.null(e$event), ev)
  expect_lt(length(progress), 50)
  expect_equal(progress[[length(progress)]]$n, 20000)
})

test_that("names are kept like lapply", {
  local_unsupervised()
  expect_equal(blick(c(a = 1, b = 2), identity), list(a = 1, b = 2))
})
