test_that("tick with a total", {
  local_supervised()
  ev <- magic_lines(tick(5, 10))
  expect_equal(ev, list(list(n = 5, total = 10, unit = "it")))
})

test_that("tick without a total omits it", {
  local_supervised()
  ev <- magic_lines(tick(5, unit = "row"))
  expect_equal(ev, list(list(n = 5, unit = "row")))
})

test_that("tick clamps n to total", {
  local_supervised()
  expect_equal(magic_lines(tick(12, 10))[[1]]$n, 10)
})

test_that("start_task and end_task", {
  local_supervised()
  expect_equal(magic_lines(start_task("Phase 1")), list(list(event = "start", label = "Phase 1")))
  expect_equal(magic_lines(end_task()), list(list(event = "end")))
})

test_that("manual helpers are silent when unsupervised", {
  local_unsupervised()
  out <- utils::capture.output({
    start_task("x")
    tick(1, 2)
    end_task()
  })
  expect_identical(out, character())
})

test_that("tick validates its arguments", {
  local_supervised()
  expect_error(tick(-1), "n")
  expect_error(tick(1, 0), "total")
})
