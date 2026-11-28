// Command agent is the SCTE Monitor & Fixer media agent.
//
// Phase 0: it only prints its version. The SRT pipeline arrives in Phase 1.
package main

import (
	"fmt"

	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/version"
)

func main() {
	fmt.Println(version.String())
}
