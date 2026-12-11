package client

import (
	"github.com/meshcloud/meshstack-cli/client/types"
	"github.com/meshcloud/meshstack-cli/client/types/enum"
)

type MeshMailboxTopic string

var (
	MeshMailboxTopics                                    = enum.Enum[MeshMailboxTopic]{}
	MeshMailboxTopicNewTenant                            = MeshMailboxTopics.Entry("NEW_TENANT")
	MeshMailboxTopicTenantMarkedForDeletion              = MeshMailboxTopics.Entry("TENANT_MARKED_FOR_DELETION")
	MeshMailboxTopicReplicationFailed                    = MeshMailboxTopics.Entry("REPLICATION_FAILED")
	MeshMailboxTopicQuotaRequest                         = MeshMailboxTopics.Entry("QUOTA_REQUEST")
	MeshMailboxTopicPlatformOperations                   = MeshMailboxTopics.Entry("PLATFORM_OPERATIONS")
	MeshMailboxTopicProductReleasesAndUpdates            = MeshMailboxTopics.Entry("PRODUCT_RELEASES_AND_UPDATES")
	MeshMailboxTopicSecurityAdvisoriesAndBreakingChanges = MeshMailboxTopics.Entry("SECURITY_ADVISORIES_AND_BREAKING_CHANGES")
	MeshMailboxTopicFinopsAndBilling                     = MeshMailboxTopics.Entry("FINOPS_AND_BILLING")
)

type MeshMailbox struct {
	Metadata MeshMailboxMetadata `json:"metadata" tfsdk:"metadata"`
	Spec     MeshMailboxSpec     `json:"spec" tfsdk:"spec"`
	Status   *MeshMailboxStatus  `json:"status,omitzero" tfsdk:"-"`
}

func (m MeshMailbox) meshObjectId() string {
	return *m.Metadata.Uuid
}

type MeshMailboxMetadata struct {
	Uuid *string `json:"uuid,omitzero" tfsdk:"uuid"`
}

type MeshMailboxSpec struct {
	Email        string                                  `json:"email" tfsdk:"email"`
	Topics       types.Set[enum.Entry[MeshMailboxTopic]] `json:"topics" tfsdk:"topics"`
	PlatformRefs types.Set[MeshMailboxPlatformRef]       `json:"platformRefs" tfsdk:"platform_refs"`
}

type MeshMailboxPlatformRef struct {
	Kind string  `json:"kind" tfsdk:"kind"`
	Name *string `json:"name,omitzero" tfsdk:"name"`
	Uuid *string `json:"uuid,omitzero" tfsdk:"uuid"`
}

type MeshMailboxStatus struct {
	Lifecycle MeshLifecycle `json:"lifecycle"`
}

type MeshMailboxFilter struct {
	Topic []enum.Entry[MeshMailboxTopic] `json:"topic"`
	Email *string                        `json:"email"`
}

type MeshMailboxClient = MeshObjectClient[MeshMailbox, MeshMailboxFilter]
