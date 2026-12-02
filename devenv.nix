# Repository development shell, formatters, hooks, and local Gate checks.
{
  config,
  lib,
  pkgs,
  inputs,
  ...
}:

let
  stablePkgs = inputs.nixpkgs-stable.legacyPackages.${pkgs.stdenv.hostPlatform.system};
  goToolchain = import ./pkgs/go-toolchain.nix {
    system = pkgs.stdenv.hostPlatform.system;
  };
  elevenlabsCli = pkgs.callPackage ./pkgs/elevenlabs-cli/package.nix { };
  goEnvironment = ''
    export PATH="${lib.makeBinPath [ config.languages.go.package ]}:$PATH"
    export GOROOT="${config.languages.go.package}/share/go"
    export GOTOOLCHAIN=local
  '';
  golangciLint = pkgs.writeShellScriptBin "golangci-lint" ''
    ${goEnvironment}
    exec ${lib.getExe pkgs.golangci-lint} "$@"
  '';
  goHookFiles = "\\.go$|(^|/)go\\.(mod|sum)$|^pkgs/go-toolchain\\.nix$|^devenv\\.(nix|yaml|lock)$";
  goModuleCommand = command: ''
    ${goEnvironment}
    set -o pipefail
    cd ${lib.escapeShellArg config.devenv.root} || exit "$?"
    ${lib.getExe pkgs.git} ls-files -z --cached --others --exclude-standard --deduplicate -- \
      go.mod '**/go.mod' ':(glob,exclude)**/vendor/**' |
    while IFS= read -r -d "" manifest; do
      [[ -f "$manifest" ]] || continue
      (
        cd -- "$(dirname -- "$manifest")" || exit "$?"
        ${command} "$@" ./...
      ) || exit "$?"
    done
  '';
  # Check a lockfile only when it differs from the merge-base with master.
  lockPolicyCheck = lockFile: policy: {
    exec = ''
      NIX_FLAKE_CHECKER_NO_TELEMETRY=true ${
        lib.concatStringsSep " " (lib.mapAttrsToList (name: value: "${name}=${value}") policy)
      } \
        ${lib.getExe pkgs.flake-checker} --fail-mode "$DEVENV_ROOT/${lockFile}"
    '';
    status = ''
      base=$(${lib.getExe pkgs.git} -C "$DEVENV_ROOT" merge-base HEAD origin/master) &&
        ${lib.getExe pkgs.git} -C "$DEVENV_ROOT" diff --quiet "$base" -- ${lockFile}
    '';
    before = [ "devenv:enterTest" ];
  };
  shellDialect = "bash";
  tombiFormatter = "tombi-${
    builtins.substring 0 12 (
      builtins.hashString "sha256" "${pkgs.tombi}:${config.files."tombi.toml".file}"
    )
  }";
  prettierExtensions = [
    "yaml"
    "yml"
    "json"
  ];
in

{
  languages.go = {
    enable = true;
    inherit (goToolchain) package;
  };

  outputs = {
    go-sdk = goToolchain.package;
    elevenlabs-cli = elevenlabsCli;
    rpm-voice = pkgs.callPackage ./pkgs/rpm-voice { };
  };

  treefmt = {
    enable = true;
    config = {
      programs = {
        nixfmt.enable = true;
        prettier = {
          enable = true;
          includes = map (extension: "*.${extension}") prettierExtensions;
        };
        golangci-lint = {
          enable = true;
          package = golangciLint;
        };
        shfmt = {
          enable = true;
          indent_size = 2;
          simplify = true;
        };
        rumdl-format.enable = true;
      };
      settings.formatter = {
        golangci-lint.options = lib.mkForce [
          "fmt"
          "--config"
          (toString config.files.".golangci.yml".file)
        ];
        ${tombiFormatter} = {
          command = lib.getExe pkgs.tombi;
          options = [
            "format"
            "--offline"
          ];
          includes = [ "*.toml" ];
        };
        prettier.options = [
          "--config"
          (toString config.files.".prettierrc.json".file)
        ];
        rumdl-format.options = [
          "--config"
          (toString config.files.".rumdl.toml".file)
        ];
        shfmt.options = [
          "-ln"
          shellDialect
        ];
      };
    };
  };

  files = {
    ".golangci.yml".yaml = {
      version = "2";
      run = {
        modules-download-mode = "readonly";
        relative-path-mode = "wd";
      };
      linters = {
        default = "standard";
        enable = [
          "bodyclose"
          "contextcheck"
          "copyloopvar"
          "cyclop"
          "durationcheck"
          "errorlint"
          "gocognit"
          "gosec"
          "nestif"
          "nilerr"
          "nilnil"
          "noctx"
          "nolintlint"
          "wastedassign"
        ];
        settings = {
          cyclop = {
            max-complexity = 15;
          };
          gocognit = {
            min-complexity = 15;
          };
          nestif = {
            min-complexity = 4;
          };
          nolintlint = {
            require-explanation = true;
            require-specific = true;
            allow-unused = false;
          };
        };
        exclusions.rules = [
          {
            path = "_test\\.go$";
            linters = [
              "cyclop"
              "gocognit"
              "nestif"
            ];
          }
        ];
      };
      formatters.enable = [
        "gofumpt"
        "goimports"
      ];
      issues = {
        max-issues-per-linter = 0;
        max-same-issues = 0;
      };
    };
    "tombi.toml".toml = {
      schema.enabled = false;
    };
    ".rumdl.toml".toml = {
      MD013 = {
        line-length = 80;
        reflow = true;
        reflow-mode = "semantic-line-breaks";
        code-blocks = false;
        code-spans = false;
      };
    };
    ".prettierrc.json".json = {
      embeddedLanguageFormatting = "off";
    };
    ".yamllint".text = ''
      ---
      extends: default
      rules:
        line-length: disable
        comments:
          min-spaces-from-content: 1
        braces:
          max-spaces-inside: 1
    '';
    ".prettierignore".text = lib.concatStringsSep "\n" (
      [
        "**/*"
        "!**/"
      ]
      ++ map (extension: "!**/*.${extension}") prettierExtensions
      ++ [ "" ]
    );
    ".editorconfig".text = ''
      root = true

      [{*.sh,*.bash,*.envrc,*.envrc.*}]
      shell_variant = ${shellDialect}
      indent_style = space
      indent_size = ${toString config.treefmt.config.programs.shfmt.indent_size}
      simplify = ${lib.boolToString config.treefmt.config.programs.shfmt.simplify}
    '';
    ".shellcheckrc".text = ''
      shell=${shellDialect}
      external-sources=true
      enable=check-extra-masked-returns
      enable=check-set-e-suppressed
      enable=check-unassigned-uppercase
    '';
  };

  scripts = {
    go-lint = {
      description = "Lint all Go modules; pass --fix to apply supported fixes";
      exec = goModuleCommand "${lib.getExe golangciLint} run --config ${
        config.files.".golangci.yml".file
      }";
    };
    go-test = {
      description = "Run all Go module tests with race detection";
      exec = goModuleCommand "${lib.getExe config.languages.go.package} test -race";
    };
    go-vulncheck = {
      description = "Check Go code against the live Go vulnerability database";
      exec = goModuleCommand "${lib.getExe pkgs.govulncheck}";
    };
    nix-checks = {
      description = "Build every flake check; pass a revision to check that commit";
      exec = ''
        set -euo pipefail
        cd ${lib.escapeShellArg config.devenv.root}
        git_bin=${lib.getExe pkgs.git}
        tar_bin=${lib.getExe pkgs.gnutar}
        object_format=$("$git_bin" rev-parse --show-object-format)
        tmpdir=""
        cleanup() {
          if [[ -n "$tmpdir" && -d "$tmpdir" ]]; then
            rm -rf "$tmpdir"
          fi
        }
        trap cleanup EXIT

        if [[ "$object_format" == "sha256" ]]; then
          # Nix's libgit2 cannot open SHA-256 git repos via git+file://; export
          # only tracked files to a clean temp directory so Nix never reads untracked state.
          tmpdir=$(mktemp -d)
          if (( $# > 0 )); then
            rev=$("$git_bin" rev-parse --verify "$1^{commit}")
            "$git_bin" archive --format=tar "$rev" | "$tar_bin" -x -C "$tmpdir"
          else
            "$git_bin" ls-files -z | "$tar_bin" --null -T - -cf - | "$tar_bin" -x -C "$tmpdir"
          fi
          flake="path:$tmpdir"
        else
          flake=.
          if (( $# > 0 )); then
            flake="git+file:.?rev=$("$git_bin" rev-parse --verify "$1^{commit}")"
            if [[ "$("$git_bin" rev-parse --is-shallow-repository)" == true ]]; then
              flake+="&shallow=1"
            fi
          fi
        fi

        nix build --no-link --no-update-lock-file "$flake#lib.gate.${pkgs.stdenv.hostPlatform.system}"
      '';
    };
  };

  packages = [
    elevenlabsCli
    golangciLint
    pkgs.govulncheck
  ]
  ++ (with pkgs; [
    curl
    flake-checker
    git
    jq
    nixd
    prettier
    shfmt
    sqlite
    yq
  ]);

  env = lib.optionalAttrs config.devenv.isTesting {
    TREEFMT_CI = "true";
  };

  tasks = {
    "agents:validate" = {
      description = "Validate agents/ configs offline for HIPAA ZRM, no-PHI voicemail, and route parity";
      exec = ''go run ./cmd/rpm-voice validate-agents --dir "$DEVENV_ROOT/agents"'';
    };
    "agents:graph" = {
      description = "Print the local ElevenLabs agent, tool, and test dependency graph";
      exec = ''cd "$DEVENV_ROOT/agents" && ${lib.getExe elevenlabsCli} agents graph --format ascii'';
    };
    "demo:simulate" = {
      description = "Run the offline end-to-end RPM demo (tools, signed webhooks, mock dialer)";
      exec = ''go run ./cmd/rpm-voice simulate --db "$DEVENV_ROOT/rpm-voice.db"'';
    };
    "demo:triage" = {
      description = "List anomalous calls from the local SQLite store for Slack triage";
      exec = ''go run ./cmd/rpm-voice triage --db "$DEVENV_ROOT/rpm-voice.db" --anomalies'';
    };
    "demo:report" = {
      description = "Generate the Slack-ready Markdown KPI report from local SQLite";
      exec = ''go run ./cmd/rpm-voice report --db "$DEVENV_ROOT/rpm-voice.db" --format markdown'';
    };
    "nix:checks" = {
      exec = lib.getExe config.scripts.nix-checks.scriptPackage;
      after = [ "devenv:git-hooks:run" ];
      before = [ "devenv:enterTest" ];
    };
    "devenv:git-hooks:run".after = [ "devenv:treefmt:run" ];
    "check:flake-lock" = lockPolicyCheck "flake.lock" { };
    "check:devenv-lock" = lockPolicyCheck "devenv.lock" {
      NIX_FLAKE_CHECKER_CHECK_OWNER = "false";
      NIX_FLAKE_CHECKER_CHECK_SUPPORTED = "false";
    };
  };

  # Guard processes so `devenv test` never starts the process manager lifecycle.
  processes = lib.optionalAttrs (!config.devenv.isTesting) {
    rpm-voice = {
      exec = ''
        export ELEVENLABS_WEBHOOK_SECRET="''${ELEVENLABS_WEBHOOK_SECRET:-local-dev-webhook-secret}"
        export TOOL_WEBHOOK_AUTH_TOKEN="''${TOOL_WEBHOOK_AUTH_TOKEN:-local-dev-tool-token}"
        exec go run ./cmd/rpm-voice serve --seed --addr "''${RPM_LISTEN_ADDR:-127.0.0.1:8080}" --db "''${RPM_DB_PATH:-$DEVENV_ROOT/rpm-voice.db}"
      '';
    };
  };

  git-hooks.hooks = {
    trim-trailing-whitespace = {
      enable = true;
      exclude_types = [
        "markdown"
        "diff"
      ];
      before = [ "end-of-file-fixer" ];
    };
    end-of-file-fixer = {
      enable = true;
      excludes = [ "^devenv\\.lock$" ];
      before = [ "treefmt" ];
    };
    check-added-large-files.enable = true;
    check-merge-conflicts = {
      enable = true;
      args = [ "--assume-in-merge" ];
    };
    gitleaks.enable = true;
    treefmt = {
      enable = true;
      settings.fail-on-change = true;
    };
    go-lint = {
      enable = true;
      name = "golangci-lint";
      package = config.scripts.go-lint.scriptPackage;
      entry = lib.getExe config.scripts.go-lint.scriptPackage;
      args = [ "--fix" ];
      files = goHookFiles;
      pass_filenames = false;
      after = [ "treefmt" ];
    };
    nix-checks = {
      enable = true;
      name = "Nix checks";
      entry = toString (
        pkgs.writeShellScript "nix-checks-pushed" ''
          exec ${lib.getExe config.scripts.nix-checks.scriptPackage} \
            "''${PRE_COMMIT_TO_REF:?pre-push needs the pushed commit}"
        ''
      );
      always_run = true;
      pass_filenames = false;
      stages = [ "pre-push" ];
    };
    rumdl = {
      enable = true;
      always_run = true;
      pass_filenames = false;
      args = [ "." ];
      after = [ "treefmt" ];
    };
    deadnix = {
      enable = true;
      after = [ "treefmt" ];
    };
    statix = {
      enable = true;
      after = [ "treefmt" ];
    };
    actionlint = {
      enable = true;
      after = [ "treefmt" ];
    };
    zizmor = {
      enable = true;
      after = [ "treefmt" ];
      args = [
        "--offline"
        "--strict-collection"
        "--persona"
        "pedantic"
        "--min-confidence"
        "medium"
        "--no-config"
        "--no-progress"
        "--collect"
        "workflows"
        "actions"
        "dependabot"
        "--"
        "."
      ];
      files = "^\\.github/";
      types = [ "file" ];
      pass_filenames = false;
    };
    shellcheck = {
      enable = true;
      after = [ "treefmt" ];
      files = "\\.(sh|bash)$|\\.envrc(\\..*)?$";
      types = [ "file" ];
    };
    yamllint = {
      enable = true;
      after = [ "treefmt" ];
      settings.configPath = toString config.files.".yamllint".file;
    };
    tombi = {
      enable = true;
      package = pkgs.tombi;
      entry = "${lib.getExe pkgs.tombi} lint --offline";
      files = "\\.toml$";
      types = [ "file" ];
      after = [ "treefmt" ];
    };
    convco = {
      enable = true;
      # Upstream nixpkgs convco-0.7.2 fails under LIBGIT2_NO_VENDOR=1; remove once fixed.
      package =
        lib.warnIf (pkgs.convco.drvPath != "/nix/store/ls42rkd833f6s30x2rz3ajlals4vhlrv-convco-0.7.2.drv")
          ''
            devenv's regular convco derivation has changed since the stable fallback was added.
            Build and smoke-test pkgs.convco; if fixed, remove the convco package override
            and the nixpkgs-stable input from devenv.yaml and devenv.lock.
          ''
          stablePkgs.convco;
    };
  };
}
