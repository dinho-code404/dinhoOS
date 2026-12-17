#!/usr/bin/env bash
# Boot the produced DinhoOS ISO in QEMU (BIOS/syslinux) over a serial console
# and verify the installer payload from inside the booted live system.
#
# This is a real boot test: it fails if the ISO does not reach a login prompt
# or if `dinhoos-installer --verify-payload` does not exit 0.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
iso="${1:-$root/dist/dinhoos-1.0.1-x86_64.iso}"
log="${BOOT_LOG:-/tmp/dinhoos-build/boot-test.log}"

[[ -f "$iso" ]] || { echo "ISO not found: $iso" >&2; exit 2; }
command -v qemu-system-x86_64 >/dev/null || { echo "missing qemu-system-x86_64" >&2; exit 2; }
command -v expect >/dev/null || { echo "missing expect" >&2; exit 2; }

mkdir -p "$(dirname "$log")"

expect -f - "$iso" "$log" <<'EOF'
set timeout 120
set iso [lindex $argv 0]
set logfile [lindex $argv 1]

log_file -a $logfile
log_user 1

spawn qemu-system-x86_64 \
    -accel kvm -cpu host -smp 2 -m 2048 \
    -cdrom $iso -boot d \
    -netdev user,id=n0,hostfwd=tcp::18081-:8080,hostfwd=tcp::18082-:22 \
    -device virtio-net-pci,netdev=n0 \
    -display none -serial stdio -no-reboot

# The live system autologins on tty1; the serial console shows a getty.
# Skip any systemd-firstboot prompts if the image still shows them.
set logged_in 0
for {set i 0} {$i < 16} {incr i} {
    expect {
        -re "(?i)dinhoos login:|archiso login:|login:" {
            send "root\r"
            set logged_in 1
            break
        }
        -re "(?i)please enter|password|new value" { send "\r" }
        timeout { puts "\nBOOT-TEST-FAIL: no login prompt"; exit 10 }
        eof { puts "\nBOOT-TEST-FAIL: qemu exited before login"; exit 11 }
    }
}
if {!$logged_in} { puts "\nBOOT-TEST-FAIL: login never appeared"; exit 10 }

expect {
    -re "Password:" { send "\r" }
    -re "# $" { }
    timeout { }
}

send "echo BOOT-MARKER; cat /etc/hostname; ls -l /usr/share/dinhoos/install/payload/manifest.json\r"
expect {
    -re "BOOT-MARKER" { }
    timeout { puts "\nBOOT-TEST-FAIL: shell not reachable"; exit 12 }
    eof { puts "\nBOOT-TEST-FAIL: qemu exited"; exit 13 }
}

send "/usr/local/bin/dinhoos-installer --verify-payload; echo PAYLOAD_EXIT=\$?\r"
expect {
    -re "PAYLOAD_EXIT=(\[0-9\]+)" {
        set rc $expect_out(1,string)
        puts "\nBOOT-TEST: payload verify exit code $rc"
        if {$rc == 0} {
            # Verify the bundled dashboard design is served from the ISO.
            send "dinhoos-ui :8080 >/tmp/dinhoos-ui.log 2>&1 &\r"
            expect -re "# $"
            after 3000
            if {[catch {exec curl -fsS --max-time 10 http://127.0.0.1:18081/} html]} {
                puts "\nBOOT-TEST-FAIL: dashboard UI was not served from the ISO"
                send "poweroff -f\r"
                exit 21
            }
            if {![string match {*DinhoOS*} $html]} {
                puts "\nBOOT-TEST-FAIL: dashboard UI returned unexpected HTML"
                send "poweroff -f\r"
                exit 22
            }
            puts "\nBOOT-TEST: dashboard UI preview served from the ISO"
            # The live ISO must bring up networking by DHCP (NetworkManager).
            after 2000
            send "ip -4 -o addr show scope global\r"
            expect {
                -re "10\\.0\\.2\\.\[0-9\]+" {
                    puts "\nBOOT-TEST: live network has DHCP address"
                    # Live ISO sshd must accept the build-host key.
                    set sshok 0
                    for {set s 0} {$s < 10} {incr s} {
                        if {![catch {exec ssh -i $env(HOME)/.ssh/dinhoos_live_ed25519 \
                            -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null \
                            -o BatchMode=yes -o ConnectTimeout=5 -p 18082 \
                            root@127.0.0.1 "echo SSH_OK" 2>@1} sshout]} {
                            if {[string match {*SSH_OK*} $sshout]} { set sshok 1; break }
                        }
                        after 1000
                    }
                    if {!$sshok} {
                        puts "\nBOOT-TEST-FAIL: live ISO SSH with build-host key failed"
                        send "poweroff -f\r"
                        exit 24
                    }
                    puts "\nBOOT-TEST: live ISO SSH with build-host key works"
                }
                timeout {
                    puts "\nBOOT-TEST-FAIL: NetworkManager did not obtain an address"
                    send "poweroff -f\r"
                    exit 23
                }
            }
        }
        send "poweroff -f\r"
        if {$rc != 0} { exit 20 }
        exit 0
    }
    timeout { puts "\nBOOT-TEST-FAIL: payload verification timed out"; exit 14 }
    eof { puts "\nBOOT-TEST-FAIL: qemu exited"; exit 15 }
}
EOF
rc=$?
if [[ $rc -ne 0 ]]; then
  echo "BOOT TEST FAILED (exit $rc); log: $log" >&2
  tail -40 "$log" >&2 || true
  exit "$rc"
fi
echo "BOOT TEST PASSED: ISO boots and the installer payload verifies"
