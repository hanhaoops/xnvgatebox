#!/usr/bin/env bash
# Native Debian 10 / Linux 4.19, isolated on a disposable Actions runner.
set -euo pipefail
[[ ${GITHUB_ACTIONS:-} == true && $(id -u) == 0 ]] || exit 1
root=$(cd "$(dirname "$0")/.." && pwd)
task_vm=$(mktemp -d /tmp/xnv-debian10-vm.XXXXXXXX)
qemu_pid=''
cleanup() {
  [[ -z $qemu_pid ]] || kill "$qemu_pid" 2>/dev/null || true
  [[ -z $qemu_pid ]] || wait "$qemu_pid" 2>/dev/null || true
  if [[ -f $task_vm/failed ]]; then tail -70 "$task_vm/serial.log"; fi
  rm -rf "$task_vm"
}
trap cleanup EXIT
touch "$task_vm/failed"
# The generic image retains PPP modules; genericcloud omits CONFIG_PPP.
curl -fLsS --retry 3 --connect-timeout 15 --max-time 300 https://cloud.debian.org/images/cloud/buster/20240703-1797/debian-10-generic-amd64-20240703-1797.qcow2 -o "$task_vm/base.qcow2"
printf '%s  %s\n' ac867aab704995ccd68527be34af4c5c55ad72bff0920fb566fe2bfcf70de2062f88478ef6c0dd6daf7ab38032fa2d3278e87d6b7a0c4349a4e2178aa937e382 "$task_vm/base.qcow2" | sha512sum -c -
ssh-keygen -q -t ed25519 -N '' -f "$task_vm/key"
cat > "$task_vm/user-data" <<EOF
#cloud-config
disable_root: false
ssh_pwauth: false
users:
  - name: root
    ssh_authorized_keys:
      - $(cat "$task_vm/key.pub")
package_update: false
package_upgrade: false
runcmd:
  - [touch, /run/xnv-ci-vm]
EOF
printf 'instance-id: xnvgatebox-debian10-test\nlocal-hostname: xnvgatebox-ci\n' > "$task_vm/meta-data"
cloud-localds "$task_vm/seed.img" "$task_vm/user-data" "$task_vm/meta-data"
qemu-img create -q -f qcow2 -F qcow2 -b "$task_vm/base.qcow2" "$task_vm/disk.qcow2" 12G
task_port=$(python3 - <<'PY'
import socket
with socket.socket() as s:
 s.bind(('127.0.0.1',0));print(s.getsockname()[1])
PY
)
qemu-system-x86_64 -machine accel=kvm:tcg -cpu max -m 2048 -smp 2 -display none -serial "file:$task_vm/serial.log" \
  -drive "file=$task_vm/disk.qcow2,format=qcow2,if=virtio" -drive "file=$task_vm/seed.img,format=raw,if=virtio" \
  -netdev "user,id=net0,hostfwd=tcp:127.0.0.1:$task_port-:22" -device virtio-net-pci,netdev=net0 &
qemu_pid=$!
ssh_args=(-i "$task_vm/key" -p "$task_port" -o BatchMode=yes -o ConnectTimeout=5 -o StrictHostKeyChecking=accept-new -o "UserKnownHostsFile=$task_vm/known_hosts")
for attempt in {1..90}; do
  if ssh "${ssh_args[@]}" root@127.0.0.1 'test -f /run/xnv-ci-vm' 2>/dev/null; then break; fi
  kill -0 "$qemu_pid"
  sleep 2
done
ssh "${ssh_args[@]}" root@127.0.0.1 'uname -r; uname -r | grep -q "^4\.19\."; python3 -c '\''import ctypes,errno,os; l=ctypes.CDLL(None,use_errno=True); assert l.syscall(434,os.getpid(),0)==-1 and ctypes.get_errno()==errno.ENOSYS; print("PASS: native kernel has no pidfd_open")'\'''
git -C "$root" archive HEAD | gzip > "$task_vm/source.tar.gz"
scp_args=(-i "$task_vm/key" -P "$task_port" -o BatchMode=yes -o StrictHostKeyChecking=accept-new -o "UserKnownHostsFile=$task_vm/known_hosts")
scp "${scp_args[@]}" "$task_vm/source.tar.gz" /tmp/xnvgatebox-tests "$root/dist/xnvgatebox-linux-amd64.tar.gz" "$root/dist/checksums.txt" root@127.0.0.1:/tmp/
ssh "${ssh_args[@]}" root@127.0.0.1 'mkdir /src /package; tar -xzf /tmp/source.tar.gz -C /src; mv /tmp/xnvgatebox-linux-amd64.tar.gz /tmp/checksums.txt /package/; chmod 700 /tmp/xnvgatebox-tests; bash /src/tests/distro_install_inner.sh'
rm "$task_vm/failed"
echo 'PASS: Debian 10 native Linux 4.19 complete install/update/subscription/uninstall and parent-death recovery without pidfd'
