state=/run/router-rollback
profile=/nix/var/nix/profiles/system
unit=router-rollback

fail() { echo "$*" >&2; exit 1; }

case "${1:-}" in
  arm)
    [[ $# == 1 && $EUID == 0 ]] || fail 'Usage as root: router-rollback arm'
    install -d -m 0755 "$state"
    exec 9>"$state/lock"
    flock -n 9 || fail 'Another rollback is being armed.'
    # --collect releases both unit names when the timer and service finish.
    for suffix in timer service; do
      [[ $(systemctl show --value -p LoadState "$unit.$suffix") == not-found ]] ||
        fail "Inspect the existing $unit.$suffix before arming another rollback."
    done

    previous=$(realpath -e /run/current-system)
    candidate=$(realpath -e /home/breakds/.deploy/system)
    [[ $(realpath -e "$profile") == "$previous" ]] || fail 'Active system and profile differ.'
    [[ $candidate != "$previous" && -x "$candidate/bin/switch-to-configuration" ]] ||
      fail 'Stage the new system before arming rollback.'

    # This direct GC root keeps the captured system until the next arm.
    ln -sfnT "$previous" /nix/var/nix/gcroots/router-rollback
    rm -f -- "$state"/accept.*
    token=$(cat /proc/sys/kernel/random/uuid)
    receipt="$state/accept.$token"
    printf '%s\n' "$candidate" > "$state/candidate"
    install -o breakds -m 0600 /dev/null "$receipt"

    systemd-run --unit="$unit" --on-active=10min --collect \
      --timer-property=RemainAfterElapse=no --timer-property=AccuracySec=1s \
      --setenv="PATH=$previous/sw/bin" \
      --property="ConditionFileNotEmpty=!$receipt" \
      "$previous/sw/bin/nixos-rebuild" switch --no-reexec --store-path "$previous"
    printf 'Recovery: %s\nCandidate: %s\nAcceptance token: %s\n' "$previous" "$candidate" "$token"
    ;;
  accept)
    [[ $# == 2 && $2 =~ ^[0-9a-f-]{36}$ ]] || fail 'Usage: router-rollback accept TOKEN'
    receipt="$state/accept.$2"
    [[ -f $receipt ]] || fail 'This token does not belong to the current deployment.'
    candidate=$(cat "$state/candidate")
    [[ $(realpath -e /run/current-system) == "$candidate" && $(realpath -e "$profile") == "$candidate" ]] ||
      fail 'The staged candidate must be active and selected before acceptance.'
    [[ $(systemctl show --value -p SubState "$unit.timer") == waiting ]] || fail 'Rollback deadline passed.'
    # Only root can create receipts in this directory. A late write with a
    # stale token cannot acknowledge a later deployment.
    printf 'accepted\n' > "$receipt"
    [[ $(systemctl show --value -p SubState "$unit.timer") == waiting ]] ||
      fail 'Deadline raced acceptance. Inspect the rollback journal and active profile.'
    ;;
  *) fail 'Usage: router-rollback arm | router-rollback accept TOKEN' ;;
esac
