#!/usr/bin/env bash
# Guest-side build script for the DinhoOS ISO.
#
# It is downloaded and executed automatically by archiso's `script=` boot
# parameter inside the official Arch Linux live environment. All output is
# redirected to the serial console so the host can capture a build log.
set -euo pipefail
exec >/dev/ttyS0 2>&1
trap 'sync; umount /mnt 2>/dev/null || true; echo "DINHOOS-BUILD: exit"; poweroff -f' EXIT

echo "DINHOOS-BUILD: waiting for systemd"
systemctl is-system-running --wait || true

echo "DINHOOS-BUILD: preparing build disk"
if [[ "$(blkid -o value -s TYPE /dev/vda 2>/dev/null || true)" != "ext4" ]]; then
    mkfs.ext4 -F -q /dev/vda
fi
mkdir -p /mnt
mount /dev/vda /mnt
mkdir -p /mnt/cache /mnt/work /mnt/out
rm -rf /mnt/work/* /mnt/out/*

# Keep pacman downloads on the disk instead of the RAM-backed live root.
rm -rf /var/cache/pacman/pkg
ln -s /mnt/cache /var/cache/pacman/pkg
# A killed build can leave a signature without its package (or a .part file).
find /mnt/cache -maxdepth 1 -type f \( -name '*.part' -o -size -100k \) -delete
for sig in /mnt/cache/*.sig; do
  [[ -e "$sig" ]] || continue
  [[ -f "${sig%.sig}" ]] || rm -f "$sig"
done

echo "DINHOOS-BUILD: fetching profile"
curl -fsSL --retry 5 -o /tmp/dinhoos-profile.tar.gz http://10.0.2.2:8000/dinhoos-profile.tar.gz
mkdir -p /root/profile
tar -xzf /tmp/dinhoos-profile.tar.gz -C /root/profile
ls -l /root/profile

# Use mirrors that were measured to be fastest from the build host.
mirror=https://arch.mirror.constant.com
cat >/etc/pacman.d/mirrorlist <<'MIRRORS'
Server = https://arch.mirror.constant.com/$repo/os/$arch
Server = https://mirror.osbeck.com/archlinux/$repo/os/$arch
Server = https://mirrors.ustc.edu.cn/archlinux/$repo/os/$arch
Server = https://geo.mirror.pkgbuild.com/$repo/os/$arch
MIRRORS
awk '
  /^\[options\]/ { print; print "DisableDownloadTimeout"; print "NoProgressBar"; print "ParallelDownloads = 8"; next }
  /^ParallelDownloads/ { next }
  /^DisableDownloadTimeout/ { next }
  /^NoProgressBar/ { next }
  { print }
' /etc/pacman.conf >/tmp/pacman.conf && mv /tmp/pacman.conf /etc/pacman.conf

# The live ISO already has every build tool except xorriso (libisoburn).
# Extract mkarchiso from its package instead of upgrading the live system:
# a full `pacman -Syu` downloads ~775 MiB and can break the running pacman.
echo "DINHOOS-BUILD: installing mkarchiso and xorriso"
pkgfile="$(curl -fsSL --retry 5 "$mirror/extra/os/x86_64/extra.db" \
  | tar -xzO --wildcards 'archiso-*/desc' \
  | awk '/^%FILENAME%$/ { getline; print; exit }')"
echo "archiso package: ${pkgfile:?could not resolve archiso package filename}"
curl -fsSL --retry 5 -o /tmp/archiso.pkg.tar.zst "$mirror/extra/os/x86_64/$pkgfile"
rm -rf /tmp/archiso-pkg && mkdir -p /tmp/archiso-pkg
zstd -dcq /tmp/archiso.pkg.tar.zst | tar -xf - -C /tmp/archiso-pkg usr/bin/mkarchiso
install -m 0755 /tmp/archiso-pkg/usr/bin/mkarchiso /usr/local/bin/mkarchiso
mkarchiso -h >/tmp/mkarchiso-help.txt 2>&1 || true
head -2 /tmp/mkarchiso-help.txt

pacman -Sy --noconfirm
pacman -S --noconfirm --needed libisoburn libburn libisofs
command -v xorrisofs

echo "DINHOOS-BUILD: running mkarchiso"
mkarchiso -v -w /mnt/work -o /mnt/out /root/profile

echo "DINHOOS-BUILD: output"
ls -lh /mnt/out
sync
umount /mnt
echo "DINHOOS-BUILD: done"
