{ buildGoModule, adguardhome }:

# Use the exact DNS implementation already vendored by this router's AdGuard.
buildGoModule {
  pname = "amac-dns";
  version = "1";
  src = ./.;
  vendorHash = null;
  postPatch = ''
    cp ${adguardhome.src}/go.mod .
    ln -s ${adguardhome.goModules} vendor
  '';
  env.CGO_ENABLED = 0;
  ldflags = [ "-s" "-w" ];
  postInstall = ''
    mv "$out/bin/AdGuardHome" "$out/bin/amac-dns"
  '';
}
