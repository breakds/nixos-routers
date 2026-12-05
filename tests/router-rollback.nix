{ pkgs }:

pkgs.testers.runNixOSTest {
  name = "router-rollback";
  nodes.router = {
    imports = [ ../machines/pyrechomper/router-rollback.nix ];
    users.users.breakds.isNormalUser = true;
    nix.enable = true;
    system.switch.enable = true;
    specialisation.candidate.configuration.environment.etc."candidate".text = "candidate";
    virtualisation.useBootLoader = true;
    virtualisation.diskSize = 4096;
    virtualisation.writableStore = true;
  };

  testScript = ''
    router.start()
    router.wait_for_unit("multi-user.target")
    old = router.succeed("readlink -f /run/current-system").strip()
    candidate = router.succeed(f"readlink -e {old}/specialisation/candidate").strip()
    router.succeed(f"nix-env -p /nix/var/nix/profiles/system --set {old}")
    router.succeed("install -d -o breakds /home/breakds/.deploy")
    router.succeed(f"ln -s {candidate} /home/breakds/.deploy/system")

    def arm():
        result = router.succeed("router-rollback arm")
        return result.split("Acceptance token: ")[1].splitlines()[0]

    def switch(path):
        router.succeed(f"nixos-rebuild switch --no-reexec --store-path {path}")

    def expire():
        # Trigger the timer's actual service without waiting ten minutes.
        router.succeed("systemctl start router-rollback.service")
        router.succeed("systemctl stop router-rollback.timer")
        router.wait_until_succeeds("test $(systemctl show --value -p LoadState router-rollback.service) = not-found")

    token = arm()
    router.fail("router-rollback arm")
    router.fail(f"su breakds -s /bin/sh -c 'router-rollback accept {token}'")
    switch(candidate)
    router.succeed(f"su breakds -s /bin/sh -c 'router-rollback accept {token}'")
    expire()
    router.succeed(f"test $(readlink -f /run/current-system) = {candidate}")

    switch(old)
    new_token = arm()
    assert token != new_token
    switch(candidate)
    router.fail(f"su breakds -s /bin/sh -c 'router-rollback accept {token}'")
    expire()
    router.succeed(f"test $(readlink -f /run/current-system) = {old}")
    router.succeed(f"test $(readlink -f /nix/var/nix/profiles/system) = {old}")
  '';
}
