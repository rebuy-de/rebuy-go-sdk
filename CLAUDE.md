# rebuy-go-sdk

## Verification

* After changes to the SDK, make sure that both example projects build:
  * `cd examples/minimal && ./buildutil`
  * `cd examples/full && ./buildutil`
* If a build fails because of missing `go.sum` entries, do `go mod tidy` in the example directory first.
