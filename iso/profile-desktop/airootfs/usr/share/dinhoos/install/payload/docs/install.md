# Install (DinhoOS)

## Live ISO network

The live environment uses NetworkManager for both Ethernet and Wi-Fi. Wired
links get DHCP automatically; for Wi-Fi (as root on the console):

```sh
rfkill unblock wifi          # if the radio is soft-blocked
nmcli device wifi list
nmcli device wifi connect "SSID" password "PASSWORD"
ip -4 addr                   # confirm an address was assigned
```

The installed system enables the same NetworkManager service, so these
commands work after boot as well (as the administrator account).

SSH into the live ISO is key-only: the build embeds the public key from the
build host (`~/.ssh/dinhoos_live_ed25519.pub`) in `/root/.ssh/authorized_keys`.
From that host, connect with:

```sh
ssh -i ~/.ssh/dinhoos_live_ed25519 root@<live-iso-ip>
```

Password authentication and root-password login are disabled in both the live
and installed systems.

## Installer ISO (target flow)

1. Boot the DinhoOS installer ISO on UEFI hardware.
2. Connect the machine to the internet: the installer runs `pacstrap` and the
   live ISO does not ship a package cache.
3. Run `dinhoos-installer` (interactive) or with flags for unattended mode.
4. The installer validates: UEFI, target disk size (>= 16 GiB), disk not mounted, payload checksums, locale/timezone.
5. It partitions the disk (GPT: 512 MiB EFI FAT32 + root with the filesystem
   chosen in the wizard: ext4, btrfs or xfs), installs packages via `pacstrap`,
   copies the verified payload, enables the selected services, writes the
   network configuration, and installs systemd-boot.
6. Reboot into the installed system.

### Web installer (16-step wizard)

On the Desktop ISO the XFCE kiosk opens the web installer automatically.
On any live ISO you can start it manually (as root):

```sh
dinhoos-installer --web --web-addr 127.0.0.1:8081 \
  --web-root /usr/share/dinhoos/install/payload/web \
  --payload /usr/share/dinhoos/install/payload
# then open http://127.0.0.1:8081/install
```

The wizard steps are: Welcome, Language & Region, Hardware Detection,
Installation Mode (Standard/Minimal/Custom presets), Disk Configuration,
Storage Setup, Network Configuration, Hostname & Domain, Administrator
Account, Security Setup, System Services, Virtualization, Package
Selection, Review Configuration, Installation Progress, and Installation
Complete (reboot).

Honest scope notes:

- Hardware, disk, network, locale and timezone lists are read from the
  running live system (`/proc`, `/sys`, `locale -a`, `/usr/share/zoneinfo`).
- Storage setup supports a single disk only. RAID, LVM and ZFS are shown
  as unsupported in the wizard; the API rejects them.
- Static networking writes a NetworkManager keyfile on the installed
  system; VLANs are configured after installation.
- The server binds to loopback by default. The password is posted only to
  this local server, is never logged, and is cleared after the run.
- Installation still requires typing the exact `ERASE /dev/...` phrase in
  the Review step, and the installer core re-validates everything before
  `pacstrap` runs.
- For a no-touch-network preview, add `--dry-run`: commands are printed
  to the progress log and no disk is modified.

### Installer safety rules (enforced in code)

- Refuses non-UEFI systems.
- Refuses disks smaller than the minimum size.
- Refuses if any partition of the target disk is mounted.
- Requires explicit confirmation phrase (`ERASE /dev/...`) unless `--yes` is used in a controlled automation context.
- Never prints passwords; password input is read securely when possible.

## Post-install

- Access the dashboard over HTTPS via Caddy (default setup in services).
- Complete first-run setup using the one-time token written to `/var/lib/dinhoos/setup-token` (consumed after admin creation).

## SSH access

`openssh` is installed and `sshd` is enabled on the installed system. The
shipped `/etc/ssh/sshd_config.d/10-dinhoos.conf` disables root login and
password authentication, so before leaving the physical console:

1. log in as the administrator account created during installation,
2. add your SSH public key to `~/.ssh/authorized_keys` (`chmod 700 ~/.ssh`,
   `chmod 600 ~/.ssh/authorized_keys`),
3. verify `ssh <user>@<host>` from another machine.

The live ISO starts `sshd` with key-only authentication (see above);
installation itself is done from the local console or the web wizard.

## Development install on non-Arch hosts

Not supported. Use the ISO install path on a supported Arch-based target.
