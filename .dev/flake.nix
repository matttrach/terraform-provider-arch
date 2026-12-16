{
  description = "A reliable testing environment";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixpkgs-unstable";
    flake-utils.url = "github:numtide/flake-utils";
  };

  outputs = { self, nixpkgs, flake-utils, ... }:
    flake-utils.lib.eachSystem [ "aarch64-darwin" "x86_64-linux" "aarch64-linux" ]
      (system: let
        pkgs = nixpkgs.legacyPackages.${system};

        leftovers-version = {
          "selected" = "v0.70.0";
        };
        leftovers-prep = {
          "aarch64-darwin" = {
            "url" = "https://github.com/genevieve/leftovers/releases/download/${leftovers-version.selected}/leftovers-${leftovers-version.selected}-darwin-arm64";
            "sha" = "sha256-Tw7G538RYZrwIauN7kI68u6aKS4d/0Efh+dirL/kzoM=";
          };
          "x86_64-linux" = {
            "url" = "https://github.com/genevieve/leftovers/releases/download/${leftovers-version.selected}/leftovers-${leftovers-version.selected}-linux-amd64";
            "sha" = "sha256-D2OPjLlV5xR3f+dVHu0ld6bQajD5Rv9GLCMCk9hXlu8=";
          };
          # linux container running on darwin, actual arm linux isn't in the artifacts
          "aarch64-linux" = {
            "url" = "https://github.com/genevieve/leftovers/releases/download/${leftovers-version.selected}/leftovers-${leftovers-version.selected}-darwin-arm64";
            "sha" = "sha256-Tw7G538RYZrwIauN7kI68u6aKS4d/0Efh+dirL/kzoM=";
          };
        };
        leftovers = pkgs.stdenv.mkDerivation {
          name = "leftovers-${leftovers-version.selected}";
          src = pkgs.fetchurl {
            url = leftovers-prep."${system}".url;
            sha256 = leftovers-prep."${system}".sha;
          };
          phases = [ "installPhase" ];
          installPhase = ''
            mkdir -p $out/bin
            cp $src $out/bin/leftovers
            chmod +x $out/bin/leftovers
          '';
        };

        terraform-version = {
          "selected" = "1.17.3";
        };
        terraform-prep = {
          "aarch64-darwin" = {
            "url" = "https://releases.hashicorp.com/terraform/${terraform-version.selected}/terraform_${terraform-version.selected}_darwin_arm64.zip";
            "sha" = "sha256-HsgYaU9JBaAW802vEx6m6KBY0cj7Ax7KO2OhnR8i0YQ=";
            "checksum" = "1ec818694f4905a016f34daf131ea6e8a058d1c8fb031eca3b63a19d1f22d184";
          };
          "x86_64-linux" = {
            "url" = "https://releases.hashicorp.com/terraform/${terraform-version.selected}/terraform_${terraform-version.selected}_linux_amd64.zip";
            "sha" = "sha256-wCDaPiuearFIQRkDS/5CM6orFmn8EOJFXt3tAgzNBRA=";
            "checksum" = "c020da3e2b9e6ab1484119034bfe4233aa2b1669fc10e2455edded020ccd0510";
          };
          # linux container running on darwin or arm linux
          "aarch64-linux" = {
            "url" = "https://releases.hashicorp.com/terraform/${terraform-version.selected}/terraform_${terraform-version.selected}_linux_arm64.zip";
            "sha" = "sha256-93bHm/2KucLd7zaiosJ7i0T5zQq1b35s4eOeWISphds=";
            "checksum" = "f776c79bfd8ab9c2ddef36a2a2c27b8b44f9cd0ab56f7e6ce1e39e5884a985db";
          };
        };
        terraform = pkgs.stdenv.mkDerivation {
          name = "terraform-${terraform-version.selected}";
          src = pkgs.fetchurl {
            url = terraform-prep."${system}".url;
            sha256 = terraform-prep."${system}".sha;
          };
          checksum = terraform-prep."${system}".checksum;
          nativeBuildInputs = [ pkgs.unzip ];
          phases = [ "installPhase" ];
          installPhase = ''
            echo "$checksum  $src" | sha256sum -c -
            install -d $out/bin
            unzip -o $src -d $out/bin
            chmod +x $out/bin/terraform
          '';
        };

        gemini-cli = pkgs.gemini-cli-bin.overrideAttrs (oldAttrs: rec {
          version = "0.62.0";
          src = pkgs.fetchzip {
            url = "https://github.com/google-gemini/gemini-cli/releases/download/v${version}/gemini-cli-bundle.zip";
            hash = "sha256-OJx8+Lu/QPszslPzot3d3LgefU+XVR0uI7AWXIsLLhY=";
            stripRoot = false;
          };
        });

        macVscode = pkgs.writeShellScriptBin "code" ''
          exec /usr/local/bin/code "$@"
        '';

        swVers = pkgs.writeShellScriptBin "sw_vers" ''
          exec /usr/bin/sw_vers "$@"
        '';

        zshToBash = pkgs.writeShellScriptBin "zsh" ''
          exec bash "$@"
        '';

        initNodeEnv = pkgs.writeShellScriptBin "init-node-env" ''
          echo "Setting up Node environment..."
          if [ ! -f package.json ]; then
            npm init -y
          fi
          if ls eslint.config.* 1> /dev/null 2>&1; then
            echo "ESLint config already exists, skipping."
          else
            npm init @eslint/config@latest
          fi
        '';

        unfreePkgs = import nixpkgs {
          inherit system;
          config = {
            allowUnfree = true;
          };
        };

        claude-code = unfreePkgs.claude-code;
        github-copilot-cli = unfreePkgs.github-copilot-cli;
        antigravity-cli = unfreePkgs.antigravity-cli;

        # Just what `make sidecar` and `make lint` need, so the CI lint job stays small.
        lintPackages = [
          terraform
        ] ++ (with pkgs; [
          actionlint
          bashInteractive
          cspell
          eslint
          git
          gitleaks
          go
          golangci-lint
          markdownlint-cli
          nodejs_24
          prettier
          shellcheck
          shfmt
          which
        ]);

        ciPackages = lintPackages ++ [
          leftovers
          github-copilot-cli
        ] ++ (with pkgs; [
          age
          awscli2
          curl
          dig
          docker-client
          docker-compose
          gh
          gnupg
          google-cloud-sdk
          goreleaser
          gotestfmt
          gotestsum
          jq
          kubectl
          kubernetes-helm
          less
          openssh
          openssl
          ripgrep
          tflint
          tfsec
          time
          tree
          trivy
          updatecli
          vim
          xz
          yq-go
        ]);

        devPackages = ciPackages ++ [
          initNodeEnv
          gemini-cli
          antigravity-cli
          claude-code
        ] ++ (if pkgs.stdenv.hostPlatform.isDarwin then [
          macVscode
          swVers
          zshToBash
          pkgs.pinentry_mac
          pkgs.colima
          pkgs.age-plugin-se
        ] else []);

        lintShellPackage = pkgs.symlinkJoin {
          name = "lint-shell-package";
          paths = [
            (pkgs.buildEnv {
              name = "lint-shell-env";
              paths = lintPackages;
            })
          ];
        };

        ciShellPackage = pkgs.symlinkJoin {
          name = "ci-shell-package";
          paths = [
            (pkgs.buildEnv {
              name = "ci-shell-env";
              paths = ciPackages;
            })
          ];
        };

        devShellPackage = pkgs.symlinkJoin {
          name = "dev-shell-package";
          paths = [
            (pkgs.buildEnv {
              name = "dev-shell-env";
              paths = devPackages;
            })
          ];
        };
        in
        {
          packages.default = devShellPackage;
          packages.ci = ciShellPackage;
          packages.lint = lintShellPackage;

          devShells.default = pkgs.mkShell {
            buildInputs = [ devShellPackage ];
            shellHook = ''
            '';
          };

          devShells.ci = pkgs.mkShell {
            buildInputs = [ ciShellPackage ];
            shellHook = ''
            '';
          };

          devShells.lint = pkgs.mkShell {
            buildInputs = [ lintShellPackage ];
            shellHook = ''
            '';
          };
        }
      );
}
