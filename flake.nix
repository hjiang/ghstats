{
  description = "ghstats — GitHub org productivity report generator";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    flake-utils.url = "github:numtide/flake-utils";
  };

  outputs = { self, nixpkgs, flake-utils }:
    flake-utils.lib.eachDefaultSystem (system:
      let
        pkgs = import nixpkgs { inherit system; };
      in {
        devShells.default = pkgs.mkShell {
          packages = with pkgs; [
            go
            gopls
            gotools
            go-tools          # staticcheck
            golangci-lint
            gofumpt
            gh
          ];

          shellHook = ''
            export GOFLAGS="-mod=mod"
            echo "ghstats dev shell — go $(go version | awk '{print $3}')"
          '';
        };
      });
}
