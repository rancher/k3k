package cmds

import (
	"github.com/sirupsen/logrus"
	"github.com/spf13/cobra"
)

// CobraFlagKubeconfigOut registers the flags controlling the standalone kubeconfig file.
func CobraFlagKubeconfigOut(cmd *cobra.Command, out *string) {
	cmd.Flags().StringVar(out, "out", "", "also write a standalone kubeconfig of the cluster to this path")
	cmd.Flags().Bool("no-out", false, "do not write a standalone kubeconfig file")

	if err := cmd.Flags().MarkDeprecated("no-out", "a standalone kubeconfig is only written with --out"); err != nil {
		logrus.Fatal(err)
	}

	cmd.MarkFlagsMutuallyExclusive("out", "no-out")

	if err := cmd.MarkFlagFilename("out"); err != nil {
		logrus.Fatal(err)
	}
}
