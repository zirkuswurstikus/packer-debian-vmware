# CLAUDE.md — AI Assistant Guide for packer-debian-vmware

This file provides context for AI assistants (e.g., Claude Code) working in this repository.

## Project Overview

This repository builds a **Debian 12.9 ARM64 Vagrant box for VMware Fusion** on Apple Silicon Macs. The workflow is:

1. **Packer** installs Debian 12.9 ARM64 via an automated preseed onto a VMware VM
2. **Shell scripts** configure the base system (user, IPv6, packages, VMware tools)
3. **Ansible** applies additional configuration (tools, aliases, MOTD)
4. **Vagrant** packages the result as a `.box` file for reuse

Target audience: personal lab environments on Apple Silicon Macs running VMware Fusion.

---

## Repository Structure

```
packer-debian-vmware/
├── source.pkr.hcl          # Packer build definition (variables, source, build)
├── Makefile                 # Orchestration: build, test, clean, init
├── Vagrantfile              # Vagrant config for testing the built box
├── playbook.yaml            # Root Ansible playbook (imports plays/bootstrap.yml)
├── ansible.cfg              # Ansible configuration (SSH, output, caching)
├── README.adoc              # End-user documentation (AsciiDoc)
├── http/
│   └── preseed.cfg          # Debian Installer automated preseed configuration
├── plays/
│   └── bootstrap.yml        # Main Ansible play (packages, vim, bat, aliases, MOTD)
└── scripts/
    ├── create-user.sh        # Adds Vagrant SSH public key for vagrant user
    ├── disable-ipv6.sh       # Disables IPv6 via sysctl
    └── install.sh            # System update, VMware tools, disk shrink/zero
```

---

## Key Files and Their Roles

### `source.pkr.hcl`
Central Packer configuration. Defines:
- **Variables** with defaults (iso_url, checksums, VM specs, credentials)
- **Required Packer version:** exactly `1.11.2`
- **Required plugins:** `vmware` v1.1.0, `vagrant` post-processor v1.1.5
- **`source "vmware-iso"`** block: EFI/UEFI boot, NVME disk, vmxnet3 NIC, hw version 20
- **`build`** block: three shell provisioners + Vagrant post-processor (compression level 9)

### `Makefile`
Single entry point for all operations. Key variables at the top:

| Variable | Default | Purpose |
|---|---|---|
| `PACKER_CACHE_DIR` | `/tmp/packer_cache` | Cache for ISO and plugins |
| `OUT_DIR` | `$(PACKER_CACHE_DIR)/out` | Output `.box` file location |
| `VM_NAME` | `Packer_Debian_12.9_arm64` | VMware display name |
| `VM_CPUS` | `8` | vCPUs for build VM |
| `VM_MEMORY` | `2048` | RAM in MB |
| `ISO_URL` | Debian 12.9 ARM64 netinstall | Remote ISO URL |
| `ISO_CHECKSUM` | SHA512 hash | Verifies ISO integrity |
| `BOX_NAME` | `debian12-arm64` | Vagrant box identifier |

### `http/preseed.cfg`
Fully automated Debian Installer configuration:
- Locale: `en_US.UTF-8`, keyboard: German (`de`)
- Hostname: `mcp`, domain: `ewmt.int`
- Default credentials: `vagrant`/`vagrant` (root and user)
- User groups include `sudo`
- Partitioning: LVM, atomic layout
- Extra packages: `sudo`, `openssh-server`

### `scripts/install.sh`
Runs inside the VM during Packer build. Uses strict mode (`set -e -u -o pipefail -x`). Performs:
1. `apt-get update && upgrade && dist-upgrade`
2. Installs: curl, apt-transport-https, gpg, openssl, net-tools, unzip, **open-vm-tools**
3. Cleans apt cache and unused packages
4. Zeros free disk space (`dd if=/dev/zero of=/EMPTY`) to maximize box compression
5. Calls `vmware-toolbox-cmd disk shrink /`

### `plays/bootstrap.yml`
Idempotent Ansible play (runs as root via `become: true`):
- Updates apt cache (6h validity), upgrades packages
- Installs: htop, git, curl, wget, unzip, net-tools, ufw
- Sets timezone to UTC
- Configures vim with syntax highlighting, line numbers, 2-space tabs (tagged: `vim`)
- Installs bat with aliases `cat='batcat'` and `bat='batcat --style=full --paging=always'` (tagged: `bat`)
- Adds shell aliases: `ll`, `h`, `df`, `du`
- Creates dynamic MOTD at `/etc/update-motd.d/99-services`

---

## Development Workflow

### Full Build and Test
```bash
make all          # build + test (complete workflow)
```

### Individual Steps
```bash
make init         # Initialize Packer plugins (run once or after plugin changes)
make check-vmware # Verify VMware Fusion is installed
make build        # Run Packer build only
make test         # Validate box with Vagrant (SSH test, then destroy)
make clean        # Remove output files and packer cache
```

### Customizing the Build
Override Makefile variables on the command line:
```bash
make build VM_CPUS=4 VM_MEMORY=4096
```

### Running Ansible Independently (on a running Vagrant VM)
```bash
vagrant up
ansible-playbook -t vim playbook.yaml    # run only vim-tagged tasks
ansible-playbook -t bat playbook.yaml    # run only bat-tagged tasks
```

---

## Conventions and Patterns

### Shell Scripts
- All scripts use strict mode: `set -e -u -o pipefail`
- `install.sh` also enables trace mode (`-x`) for debugging
- Scripts are executed in order by Packer: `create-user.sh`, `disable-ipv6.sh`, `install.sh`

### Packer HCL
- Variables always have defaults; overrides come from Makefile via `-var` flags
- Packer version is pinned exactly in the `required_version` block
- Plugin versions are pinned in `required_plugins`

### Ansible
- All tasks are idempotent — safe to re-run
- Use tags (`-t vim`, `-t bat`) to run subsets of tasks
- Fact caching is enabled (jsonfile, 24h TTL) in `.cache/ansible/`
- SSH host key checking is disabled (lab environment)
- Python interpreter: auto-detected (silent mode)

### Naming Conventions
- HCL variables: `snake_case`
- Makefile variables: `UPPER_SNAKE_CASE`
- Environment variables passed to Vagrant: `UPPER_SNAKE_CASE` (e.g., `BOX_URL`, `VM_MEMORY`, `VM_CPUS`)
- Ansible tags: lowercase single word (e.g., `vim`, `bat`)

### Credentials (Lab Only)
- Default SSH user: `vagrant` / password: `vagrant`
- Root password: `vagrant`
- Vagrant SSH key: official HashiCorp insecure key (downloaded from GitHub during build)
- **Do not use these credentials in production environments.**

---

## Architecture Notes

### Three-Stage Provisioning Model
```
Stage 1: Packer + preseed.cfg
  → Automated Debian installation (OS base)

Stage 2: Packer shell provisioners (scripts/)
  → create-user.sh   — SSH key setup
  → disable-ipv6.sh  — Kernel IPv6 disable
  → install.sh       — Packages, VMware tools, disk shrink

Stage 3: Vagrant + Ansible (plays/)
  → bootstrap.yml    — Dev tools, aliases, MOTD
```

### Box Size Optimization
`install.sh` zeros free space before packaging. This significantly reduces the compressed `.box` file size. The Vagrant post-processor uses compression level 9.

### ARM64 / Apple Silicon Specifics
- Hardware version: 20 (required for Apple Silicon VMware Fusion)
- Firmware: EFI (UEFI)
- Disk adapter: NVME
- Network adapter: vmxnet3
- `open-vm-tools` package (not `open-vm-tools-desktop`) is installed for ARM64 compatibility

---

## Common Issues

| Issue | Cause | Fix |
|---|---|---|
| VNC connection refused | VMware Fusion process stuck | Kill and restart VMware Fusion |
| Duplicate variable error | Multiple `.pkr.hcl` files with same variable | Ensure only `source.pkr.hcl` defines each variable |
| VMware warning messages | Non-fatal VMware Fusion warnings | Safe to ignore during build |
| Box URL not found | `BOX_URL` env var not set for `vagrant up` | Set `BOX_URL` or use default path `/tmp/packer_cache/out/packer_debian_vmware_arm64.box` |

---

## What Not to Change

- **Packer version** (`1.11.2`) and **plugin versions** are pinned intentionally — do not bump without testing
- **Hardware version 20** in `source.pkr.hcl` is required for Apple Silicon VMware Fusion compatibility
- **Vagrant insecure key** in `create-user.sh` is the standard Vagrant workflow key — this is intentional
- **Disk zeroing** in `install.sh` must happen before the Vagrant post-processor runs; do not reorder

---

## Out of Scope

- Multi-cloud (AWS, Azure, GCP) — this is VMware Fusion only
- x86_64 architecture — only ARM64 is supported
- Production hardening — this is a lab environment configuration
