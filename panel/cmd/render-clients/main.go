// Source-tree entry point for installer integration tests without an installed bridge.
package main

import (
    "log"
    "os"
    "naiveproxy-panel/internal/clientconfig"
)

func main() {
    if len(os.Args)!=4 { log.Fatal("expected plan, users and output directory") }
    if err:=clientconfig.Render(os.Args[1],os.Args[2],os.Args[3]);err!=nil { log.Fatal(err) }
}
