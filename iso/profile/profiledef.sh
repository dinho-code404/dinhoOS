#!/usr/bin/env bash
# shellcheck disable=SC2034
# DinhoOS archiso profile definition.
# Build with: mkarchiso -v -w <workdir> -o <outdir> <this directory>

iso_name="dinhoos"
iso_label="DINHOOS_202611"
iso_publisher="DinhoOS"
iso_application="DinhoOS Home Server"
iso_version="1.0.1"
install_dir="dinhoos"
# Headless home servers need serial console access for recovery and the
# automated ISO boot test; tty1 remains the primary console on a monitor.
# mkarchiso expands this as a scalar string, not as an array.
kernel_params_x86_64="console=tty0 console=ttyS0,115200"
buildmodes=('iso')
bootmodes=('bios.syslinux' 'uefi.systemd-boot')
pacman_conf="pacman.conf"
airootfs_image_type="squashfs"
airootfs_image_tool_options=('-comp' 'xz' '-Xbcj' 'x86' '-b' '1M' '-Xdict-size' '1M')
file_permissions=(
  ["/etc/shadow"]="0:0:400"
  ["/root"]="0:0:750"
  ["/root/.ssh"]="0:0:700"
  ["/root/.ssh/authorized_keys"]="0:0:600"
  ["/etc/ssh/sshd_config.d/10-dinhoos-live.conf"]="0:0:644"
  ["/usr/local/bin/dinhoos-installer"]="0:0:755"
  ["/usr/local/bin/dinhoos-setup"]="0:0:755"
  ["/usr/local/bin/dinhoos-ui"]="0:0:755"
  ["/usr/share/dinhoos/install/payload/bin/dinhoos-core"]="0:0:755"
  ["/usr/share/dinhoos/install/payload/bin/dinhoos-helper"]="0:0:755"
)
