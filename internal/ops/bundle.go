package ops

import (
	"context"

	"github.com/tbxark/proxyforge/internal/deploy"
)

// PushFile puts content at remotePath on the host, replacing the file in one rename.
func PushFile(ctx context.Context, remote Remote, remotePath, content string) error {
	_, err := run(ctx, remote, deploy.PushFileScript(remotePath), content, "upload "+remotePath)
	return err
}
