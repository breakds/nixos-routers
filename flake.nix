{
  description = "Collection of my NixOS machines";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-26.11";
  };

  outputs = { self, nixpkgs, ... }@inputs: {
    checks.x86_64-linux.router-rollback = import ./tests/router-rollback.nix {
      pkgs = nixpkgs.legacyPackages.x86_64-linux;
    };

    nixosConfigurations = {
      # The router pyrechomper is a topton mini PC with Intel N5105
      # quad cores.
      pyrechomper = nixpkgs.lib.nixosSystem {
        system = "x86_64-linux";
        modules = [
          ./machines/pyrechomper
        ];
      };
    };
  };
}
