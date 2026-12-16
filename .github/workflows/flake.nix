{
  description = "Tool shells for the CI jobs in .github/workflows";

  # The inputs and flake.lock match .dev/flake.nix, so CI and local dev shells get the same tool
  # versions. make lint-flake-lock fails when the two locks pin different nixpkgs revisions.
  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixpkgs-unstable";
    flake-utils.url = "github:numtide/flake-utils";
  };

  outputs = { self, nixpkgs, flake-utils, ... }:
    flake-utils.lib.eachSystem [ "aarch64-darwin" "x86_64-linux" "aarch64-linux" ]
      (system: let
        pkgs = nixpkgs.legacyPackages.${system};

        # Terraform from releases.hashicorp.com, one derivation per minor version the acceptance
        # tests cover. "sha" is the fetchurl hash and "checksum" is the line from the release's
        # SHA256SUMS, the same as .dev/flake.nix.
        mkTerraform = version: prep: pkgs.stdenv.mkDerivation {
          name = "terraform-${version}";
          src = pkgs.fetchurl {
            url = prep."${system}".url;
            sha256 = prep."${system}".sha;
          };
          checksum = prep."${system}".checksum;
          nativeBuildInputs = [ pkgs.unzip ];
          phases = [ "installPhase" ];
          installPhase = ''
            echo "$checksum  $src" | sha256sum -c -
            install -d $out/bin
            unzip -o $src -d $out/bin
            chmod +x $out/bin/terraform
          '';
        };

        terraform-1-16-version = "1.16.7";
        terraform-1-16 = mkTerraform terraform-1-16-version {
          "aarch64-darwin" = {
            "url" = "https://releases.hashicorp.com/terraform/${terraform-1-16-version}/terraform_${terraform-1-16-version}_darwin_arm64.zip";
            "sha" = "sha256-gemNkYbgzRvIjK6yQDRT/dS97t1XTKTb6PtqKIDJxRo=";
            "checksum" = "81e98d9186e0cd1bc88caeb2403453fdd4bdeedd574ca4dbe8fb6a2880c9c51a";
          };
          "x86_64-linux" = {
            "url" = "https://releases.hashicorp.com/terraform/${terraform-1-16-version}/terraform_${terraform-1-16-version}_linux_amd64.zip";
            "sha" = "sha256-VFTvz3/IfwwhExEbmlxxgvDKHG8PI6HhEKUHcKj+Rzs=";
            "checksum" = "5454efcf7fc87f0c2113111b9a5c7182f0ca1c6f0f23a1e110a50770a8fe473b";
          };
          "aarch64-linux" = {
            "url" = "https://releases.hashicorp.com/terraform/${terraform-1-16-version}/terraform_${terraform-1-16-version}_linux_arm64.zip";
            "sha" = "sha256-LWo/EJjelPFnKqpOaHPvka3p6sOIUdOkA+IAkZMgjeQ=";
            "checksum" = "2d6a3f1098de94f1672aaa4e6873ef91ade9eac38851d3a403e2009193208de4";
          };
        };

        terraform-1-17-version = "1.17.3";
        terraform-1-17 = mkTerraform terraform-1-17-version {
          "aarch64-darwin" = {
            "url" = "https://releases.hashicorp.com/terraform/${terraform-1-17-version}/terraform_${terraform-1-17-version}_darwin_arm64.zip";
            "sha" = "sha256-HsgYaU9JBaAW802vEx6m6KBY0cj7Ax7KO2OhnR8i0YQ=";
            "checksum" = "1ec818694f4905a016f34daf131ea6e8a058d1c8fb031eca3b63a19d1f22d184";
          };
          "x86_64-linux" = {
            "url" = "https://releases.hashicorp.com/terraform/${terraform-1-17-version}/terraform_${terraform-1-17-version}_linux_amd64.zip";
            "sha" = "sha256-wCDaPiuearFIQRkDS/5CM6orFmn8EOJFXt3tAgzNBRA=";
            "checksum" = "c020da3e2b9e6ab1484119034bfe4233aa2b1669fc10e2455edded020ccd0510";
          };
          "aarch64-linux" = {
            "url" = "https://releases.hashicorp.com/terraform/${terraform-1-17-version}/terraform_${terraform-1-17-version}_linux_arm64.zip";
            "sha" = "sha256-93bHm/2KucLd7zaiosJ7i0T5zQq1b35s4eOeWISphds=";
            "checksum" = "f776c79bfd8ab9c2ddef36a2a2c27b8b44f9cd0ab56f7e6ce1e39e5884a985db";
          };
        };

        # What every job needs: make sidecar and the Go build.
        basePackages = with pkgs; [
          bashInteractive
          git
          go
          nodejs_24
          which
        ];

        # make lint: every lint suite, plus jq for make lint-flake-lock.
        lintPackages = basePackages ++ [
          terraform-1-17
        ] ++ (with pkgs; [
          actionlint
          cspell
          eslint
          gitleaks
          golangci-lint
          jq
          markdownlint-cli
          prettier
          shellcheck
          shfmt
        ]);

        # test.sh compile and unit, and make generate (terraform fmt, tfplugindocs). The unit
        # tests' summary (test/summarize.sh) reads gotestsum's JSON with jq.
        testTools = with pkgs; [
          gotestsum
          jq
        ];
        testPackages = basePackages ++ testTools ++ [ terraform-1-17 ];

        # test.sh acc, against each Terraform version in the acceptance matrix.
        accTf116Packages = basePackages ++ testTools ++ [ terraform-1-16 ];
        accTf117Packages = basePackages ++ testTools ++ [ terraform-1-17 ];

        mkShellPackage = name: paths: pkgs.symlinkJoin {
          name = "${name}-shell-package";
          paths = [
            (pkgs.buildEnv {
              name = "${name}-shell-env";
              inherit paths;
            })
          ];
        };

        mkCiShell = shellPackage: pkgs.mkShell {
          buildInputs = [ shellPackage ];
          shellHook = ''
          '';
        };

        lintShellPackage = mkShellPackage "lint" lintPackages;
        testShellPackage = mkShellPackage "test" testPackages;
        accTf116ShellPackage = mkShellPackage "acc-tf-1-16" accTf116Packages;
        accTf117ShellPackage = mkShellPackage "acc-tf-1-17" accTf117Packages;
        in
        {
          packages.lint = lintShellPackage;
          packages.test = testShellPackage;
          packages.acc-tf-1-16 = accTf116ShellPackage;
          packages.acc-tf-1-17 = accTf117ShellPackage;

          devShells.lint = mkCiShell lintShellPackage;
          devShells.test = mkCiShell testShellPackage;
          devShells.acc-tf-1-16 = mkCiShell accTf116ShellPackage;
          devShells.acc-tf-1-17 = mkCiShell accTf117ShellPackage;
        }
      );
}
