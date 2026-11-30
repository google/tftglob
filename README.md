# tftglob

`tftglob` (Terraform Target Glob) is a standalone CLI wrapper for Terraform and
OpenTofu that adds wildcard pattern matching (`*`, `?`, `**`) to `-target` flags.

It expands glob patterns against both existing state (`<bin> state list`) and
local `*.tf` declarations, preserves all native flags (`-var-file`, `-chdir`,
`-auto-approve`, `-destroy`, etc.), and attaches directly to your terminal for
interactive prompts.

## Why `tftglob`?

Shell workarounds like `terraform state list | grep ... | xargs` break on
`-var-file`, lose TTY interactivity, and miss newly declared resources that are
not yet in state. `tftglob` handles all three with zero external dependencies
and refuses to run Terraform if any glob matches zero addresses.

## Installation

```sh
go install github.com/google/tftglob/cmd/tftglob@latest
```

Or build from source:

```sh
go build -o bin/tftglob ./cmd/tftglob
```

## Usage

Use `tftglob` anywhere you would run `terraform` (or set `--bin=tofu` /
`TFTGLOB_BIN=tofu` for OpenTofu). Quote glob patterns so your shell does not
expand them first.

### Before vs. After

Without `tftglob`, targeting a group of resources requires either listing every
address by hand or piping `terraform state list` through `grep`/`awk`/`xargs`:

```sh
# Before: manual targets (verbose and easy to miss new resources)
terraform plan -var-file=staging.tfvars \
  -target=aws_vpc.staging_main \
  -target=aws_subnet.staging_a \
  -target=aws_subnet.staging_b \
  -target=module.network.aws_security_group.staging_web

# Before: shell pipe hack (misses uncreated resources, fragile with flags & TTY)
terraform state list \
  | grep -E '(^|\.)staging' \
  | awk '{print "-target=" $0}' \
  | xargs -o terraform plan -var-file=staging.tfvars

# After: one readable glob covering both state and local *.tf declarations
tftglob plan -var-file=staging.tfvars -target='**.staging*'
```

### More Examples

```sh
# Target all aws_* resources whose name starts with staging
tftglob plan -target='aws*.staging*' -var-file=prod.tfvars

# Target all modules and resource types ending in staging*
tftglob plan -target='*.*.staging*'

# Target across any depth of nested modules
tftglob apply -target='**.staging*'

# Preview expanded targets without running Terraform
tftglob --dry-run plan -target='**.staging*'

# Use OpenTofu instead of Terraform
tftglob --bin=tofu plan -target='module.network.**'
```

## Glob Syntax

| Pattern | Meaning | Example Match |
| :--- | :--- | :--- |
| `*` | Matches any characters inside one dot-separated segment | `aws*.staging*` matches `aws_vpc.staging_main` |
| `?` | Matches any single character inside one segment | `aws_subnet.az?` matches `aws_subnet.az1` |
| `**` | Matches zero or more dot-separated segments | `**.staging*` matches `aws_vpc.staging` and `module.a.module.b.aws_vpc.staging` |

Bracketed Terraform instance keys (such as `module.net["eu.west"].aws_subnet.a`
and `aws_instance.web[0]`) are handled without splitting on dots inside `[...]`.

## Wrapper Flags

| Flag | Description |
| :--- | :--- |
| `--dry-run` | Print matched addresses and the expanded command without executing |
| `--bin=<path>` | Underlying binary to run (default: `TFTGLOB_BIN` or `terraform`) |
| `--no-config-scan` | Skip scanning local `*.tf` files (match state only) |
| `--no-state-scan` | Skip running `<bin> state list` (match local `*.tf` files only) |
| `--version` | Print `tftglob` version and exit |
| `--help`, `-h` | Print wrapper usage and exit |

## Safety Behavior

If any `-target` glob matches zero addresses, `tftglob` prints an error to
stderr and exits with code `1` without invoking Terraform or OpenTofu. This
prevents accidental untargeted plans or applies.

## Disclaimer

This is not an officially supported Google product. This project is not eligible
for the Google Open Source Software Vulnerability Rewards Program.
