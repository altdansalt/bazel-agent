// Command agent is the bazel-agent harness entrypoint.
//
// At this early stage it only proves out the toolchain. The real harness
// (LLM loop, tool dispatch, git-backed audit trail) is built out in stages;
// see docs/architecture.md and docs/status.md.
package main

import "fmt"

func main() {
	fmt.Println("bazel-agent: hello")
}
