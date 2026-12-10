package mailbox

import (
	"github.com/spf13/cobra"

	"github.com/meshcloud/meshstack-cli/client"
	"github.com/meshcloud/meshstack-cli/client/types/enum"
	"github.com/meshcloud/meshstack-cli/cmd/internal"
)

func newList() *cobra.Command {
	var (
		flags  internal.ListFlags
		topics []string
		email  string
	)

	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the mailboxes of the organization, newest first",
		Long: `List the mailboxes of the organization, newest first.

A mailbox is an e-mail address with the topics it is for. meshStack sends e-mails for notification topics such as NEW_TENANT. A contact topic such as FINOPS_AND_BILLING only says whom to contact.

The command needs a role that can list mailboxes, such as Organization Admin.`,
		Example: `  meshstack mailbox list
  meshstack mailbox list --topic SECURITY_ADVISORIES_AND_BREAKING_CHANGES --topic PLATFORM_OPERATIONS
  meshstack mailbox list --email platform-team@example.com -o ndjson`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			filter := client.MeshMailboxFilter{}
			for _, topic := range topics {
				filter.Topic = append(filter.Topic, enum.Entry[client.MeshMailboxTopic](topic))
			}
			if email != "" {
				filter.Email = &email
			}
			meshStack, err := internal.ResolveClient(cmd.Context())
			if err != nil {
				return err
			}
			return flags.Run(cmd, meshStack.Mailbox, filter)
		},
	}

	cmd.Flags().StringArrayVar(&topics, "topic", nil, "list the mailboxes that have this topic, or one of them when given several times: "+client.MeshMailboxTopics.Markdown())
	cmd.Flags().StringVar(&email, "email", "", "list the mailboxes of exactly this e-mail address")
	flags.Register(cmd.Flags())

	return cmd
}
