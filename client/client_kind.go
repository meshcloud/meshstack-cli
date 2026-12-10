package client

type meshObjectKind struct {
	ApiKey                         string
	BuildingBlock                  string
	BuildingBlockRun               string
	BuildingBlockDefinition        string
	BuildingBlockDefinitionVersion string
	BuildingBlockRunner            string
	EventLog                       string
	Integration                    string
	LandingZone                    string
	Location                       string
	Mailbox                        string
	PaymentMethod                  string
	Platform                       string
	PlatformType                   string
	Project                        string
	ProjectGroupBinding            string
	ProjectRole                    string
	ProjectUserBinding             string
	ServiceInstance                string
	TagDefinition                  string
	Tenant                         string
	User                           string
	Workspace                      string
	WorkspaceGroupBinding          string
	WorkspaceUserBinding           string
	WorkspaceUserGroup             string
}

var MeshObjectKind = meshObjectKind{
	ApiKey:                         "meshApiKey",
	BuildingBlock:                  "meshBuildingBlock",
	BuildingBlockRun:               "meshBuildingBlockRun",
	BuildingBlockDefinition:        "meshBuildingBlockDefinition",
	BuildingBlockDefinitionVersion: "meshBuildingBlockDefinitionVersion",
	BuildingBlockRunner:            "meshBuildingBlockRunner",
	EventLog:                       "meshEventLog",
	Integration:                    "meshIntegration",
	LandingZone:                    "meshLandingZone",
	Location:                       "meshLocation",
	Mailbox:                        "meshMailbox",
	PaymentMethod:                  "meshPaymentMethod",
	Platform:                       "meshPlatform",
	PlatformType:                   "meshPlatformType",
	Project:                        "meshProject",
	ProjectGroupBinding:            "meshProjectGroupBinding",
	ProjectRole:                    "meshProjectRole",
	ProjectUserBinding:             "meshProjectUserBinding",
	ServiceInstance:                "meshServiceInstance",
	TagDefinition:                  "meshTagDefinition",
	Tenant:                         "meshTenant",
	User:                           "meshUser",
	Workspace:                      "meshWorkspace",
	WorkspaceGroupBinding:          "meshWorkspaceGroupBinding",
	WorkspaceUserBinding:           "meshWorkspaceUserBinding",
	WorkspaceUserGroup:             "meshWorkspaceUserGroup",
}
