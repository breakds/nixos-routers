{ pkgs, ... }:

{
  environment.systemPackages = [
    (pkgs.writeShellApplication {
      name = "router-rollback";
      runtimeInputs = [ pkgs.coreutils pkgs.util-linux pkgs.systemd ];
      text = builtins.readFile ./router-rollback.sh;
    })
  ];
}
