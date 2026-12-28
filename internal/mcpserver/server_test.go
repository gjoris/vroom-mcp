package mcpserver

import (
	"context"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/gjoris/vroom-mcp/internal/vroom"
)

// Release builds set Version with -ldflags -X; the server must report it.
func TestServerReportsBuildVersion(t *testing.T) {
	orig := Version
	defer func() { Version = orig }()
	Version = "1.2.3"

	ctx := context.Background()
	ct, st := mcp.NewInMemoryTransports()
	if _, err := New(&vroom.Service{C: vroom.NewClient()}).Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	sess, err := mcp.NewClient(&mcp.Implementation{Name: "t", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	if v := sess.InitializeResult().ServerInfo.Version; v != "1.2.3" {
		t.Fatalf("version %q", v)
	}
}
