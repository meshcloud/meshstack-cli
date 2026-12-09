terraform {
  required_version = ">= 1.0"

  required_providers {
    github = {
      source  = "integrations/github"
      version = "~> 6.13"
    }
    restapi = {
      source  = "Mastercard/restapi"
      version = "~> 3.0"
    }
  }

  backend "gcs" {
    bucket = "meshcloud-tf-states"
    prefix = "meshstack-cli/infra/github"
  }
}

provider "github" {
  owner = "meshcloud"
}

# integrations/github has no resource for Actions policies yet.
provider "restapi" {
  uri                  = "https://api.github.com"
  bearer_token         = var.github_token
  write_returns_object = true
  headers = {
    Accept                 = "application/vnd.github+json"
    "X-GitHub-Api-Version" = "2022-11-28"
  }
}

variable "github_token" {
  description = "GitHub token with admin rights on the repository, for the Actions policy, such as `gh auth token`"
  type        = string
  sensitive   = true
}
