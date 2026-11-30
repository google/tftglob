# Copyright 2026 Google LLC
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

# Local zero-cost sandbox using built-in terraform_data (Terraform 1.4+ / OpenTofu).
# Requires no cloud credentials or external provider downloads.

variable "env_label" {
  type    = string
  default = "default"
}

resource "terraform_data" "staging_api" {
  input = "staging-api-${var.env_label}"
}

resource "terraform_data" "staging_worker" {
  for_each = toset(["eu.west", "us.east"])
  input    = "staging-worker-${each.key}"
}

resource "terraform_data" "prod_api" {
  input = "prod-api-${var.env_label}"
}

module "network" {
  source    = "./modules/network"
  env_label = var.env_label
}
