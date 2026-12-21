package client

import (
	"context"
	"time"

	"github.com/meshcloud/meshstack-cli/client/types"
	"github.com/meshcloud/meshstack-cli/client/types/hal"
)

type MeshApiKeyMetadata = MeshObjectByUuidMetadata

type MeshApiKey struct {
	Metadata MeshApiKeyMetadata `json:"metadata" tfsdk:"metadata"`
	Spec     MeshApiKeySpec     `json:"spec" tfsdk:"spec"`
	Status   *MeshApiKeyStatus  `json:"status,omitzero" tfsdk:"status"`
	Links    hal.Links          `json:"_links,omitzero" tfsdk:"-"`
}

func (k MeshApiKey) RotateSecret(ctx context.Context) (MeshApiKey, error) {
	return k.Links.Post[MeshApiKey](ctx, "rotateSecret", nil)
}

func (k MeshApiKey) meshObjectId() string {
	return k.Metadata.meshObjectId()
}

type MeshApiKeySpec struct {
	DisplayName string                   `json:"displayName" tfsdk:"display_name"`
	Permissions types.Set[ApiPermission] `json:"permissions" tfsdk:"permissions"`
	ExpiresAt   *string                  `json:"expiresAt,omitzero" tfsdk:"expires_at"`
}

type MeshApiKeyStatus struct {
	ClientId     string    `json:"clientId" tfsdk:"client_id"`
	ClientSecret *string   `json:"clientSecret,omitzero" tfsdk:"client_secret"`
	ExpiresAt    time.Time `json:"expiresAt,omitzero" tfsdk:"expires_at"`
}

type MeshApiKeyClient = MeshObjectClient[MeshApiKey, NoFilter]
