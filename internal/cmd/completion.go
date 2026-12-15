package cmd

import (
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
)

// Shell completion support: `harbormaster completion <shell>` prints
// a static completion script for bash/zsh/fish/powershell (commands,
// subcommands, and flags from the grammar below). The UI console
// mirrors the same grammar for in-browser Tab completion — keep the
// two in sync when adding commands or flags.

var completionCommands = []string{
	"serve", "cluster", "drydock", "barrelman", "status", "credential", "config", "export", "plan", "apply", "validate", "completion", "version", "help",
}

var completionSubcommands = map[string][]string{
	"cluster":    {"list", "create", "delete", "kubeconfig"},
	"drydock":    {"list", "info", "fields", "install", "delete", "remove"},
	"barrelman":  {"list", "info", "fields", "install", "delete", "remove", "test"},
	"credential": {"get-token"},
	"config":     {"view", "set-context", "use-context", "get-contexts", "delete-context", "current-context"},
	"completion": {"bash", "zsh", "fish", "powershell"},
}

var completionFlags = map[string][]string{
	"": {
		"-h", "--help", "-v", "--version",
	},
	"serve": {
		"--addr", "--store", "--data-dir", "--log-level", "--auth-token",
		"--auth-username", "--auth-password", "--quartermaster-key", "--quartermaster-key-file", "--insecure-ssh-hostkey",
		"--oidc-issuer-url", "--oidc-client-id", "--oidc-redirect-url",
		"--default-role", "--token-role", "--detached", "-h", "--help",
	},
	"cluster":              {"--server", "--token", "-h", "--help"},
	"cluster list":         {"--server", "--token", "-h", "--help"},
	"cluster create":       {"-f", "--platform", "--conn", "--additional", "--force", "--wait", "--server", "--token", "-h", "--help"},
	"cluster delete":       {"--name", "--wait", "--server", "--token", "-h", "--help"},
	"cluster kubeconfig":   {"--name", "--out", "--server", "--token", "-h", "--help"},
	"drydock":              {"--server", "--token", "-h", "--help"},
	"drydock list":         {"--server", "--token", "-h", "--help"},
	"drydock info":         {"--server", "--token", "-h", "--help"},
	"drydock fields":       {"--server", "--token", "-h", "--help"},
	"drydock install":      {"--version", "--from-source", "--allow-unverified", "--server", "--token", "-h", "--help"},
	"drydock delete":       {"--yes", "--server", "--token", "-h", "--help"},
	"drydock remove":       {"--yes", "--server", "--token", "-h", "--help"},
	"barrelman":            {"--server", "--token", "-h", "--help"},
	"barrelman list":       {"--server", "--token", "-h", "--help"},
	"barrelman info":       {"--server", "--token", "-h", "--help"},
	"barrelman fields":     {"--server", "--token", "-h", "--help"},
	"barrelman install":    {"--name", "--readme", "--server", "--token", "-h", "--help"},
	"barrelman delete":     {"--yes", "--server", "--token", "-h", "--help"},
	"barrelman remove":     {"--yes", "--server", "--token", "-h", "--help"},
	"barrelman test":       {"--severity", "--title", "--body", "--server", "--token", "-h", "--help"},
	"status":               {"--cluster", "--server", "--token", "-h", "--help"},
	"credential":           {"-h", "--help"},
	"credential get-token": {"--issuer", "--data-dir", "--subject", "--client-id", "-h", "--help"},
	"config":               {"-h", "--help"},
	"config set-context":   {"--server", "--token", "--user", "--current", "-h", "--help"},
	"export":               {"--server", "--token", "-o", "--out", "-h", "--help"},
	"plan":                 {"-f", "--file", "--json", "--server", "--token", "-h", "--help"},
	"apply":                {"-f", "--file", "--check", "--no-wait", "--server", "--token", "-h", "--help"},
	"validate":             {"-f", "--file", "-h", "--help"},
	"completion":           {"-h", "--help"},
}

// RunCompletion prints the completion script for the requested shell.
func RunCompletion(args []string) error {
	fs := flag.NewFlagSet("completion", flag.ContinueOnError)
	positional, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	if len(positional) == 0 {
		return fmt.Errorf("shell is required: harbormaster completion <bash|zsh|fish|powershell>")
	}
	script, err := completionScript(positional[0])
	if err != nil {
		return err
	}
	if !strings.HasSuffix(script, "\n") {
		script += "\n"
	}
	fmt.Fprint(os.Stdout, script)
	return nil
}

func completionScript(shell string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(shell)) {
	case "bash":
		return bashCompletionScript(), nil
	case "zsh":
		return zshCompletionScript(), nil
	case "fish":
		return fishCompletionScript(), nil
	case "powershell", "pwsh":
		return powershellCompletionScript(), nil
	default:
		return "", fmt.Errorf("unsupported shell %q: expected bash, zsh, fish, or powershell", shell)
	}
}

func joinWords(words []string) string { return strings.Join(words, " ") }

// contextOpts returns subcommands + flags for a context key ("cluster
// create", "cluster", or "" for the top level).
func contextOpts(context string) string {
	parts := append([]string{}, completionSubcommands[context]...)
	parts = append(parts, completionFlags[context]...)
	return joinWords(parts)
}

func bashCompletionScript() string {
	commands := joinWords(completionCommands)
	topFlags := joinWords(completionFlags[""])
	clusterSub := contextOpts("cluster")
	drydockSub := contextOpts("drydock")
	barrelmanSub := contextOpts("barrelman")
	credentialSub := contextOpts("credential get-token")
	completionSub := joinWords(completionSubcommands["completion"])
	return fmt.Sprintf(`# bash completion for harbormaster (generated by `+"`harbormaster completion bash`"+`)
_harbormaster() {
    local cur prev
    COMPREPLY=()
    cur="${COMP_WORDS[COMP_CWORD]}"
    prev="${COMP_WORDS[COMP_CWORD-1]}"
    local opts=""
    case "${COMP_WORDS[1]}" in
        cluster)
            case "${COMP_WORDS[2]}" in
                create) opts="%s" ;;
                delete) opts="%s" ;;
                kubeconfig) opts="%s" ;;
                *) opts="%s" ;;
            esac
            ;;
        drydock)
            case "${COMP_WORDS[2]}" in
                install) opts="%s" ;;
                info) opts="%s" ;;
                delete|remove) opts="%s" ;;
                *) opts="%s" ;;
            esac
            ;;
        barrelman)
            case "${COMP_WORDS[2]}" in
                install) opts="%s" ;;
                test) opts="%s" ;;
                delete|remove) opts="%s" ;;
                *) opts="%s" ;;
            esac
            ;;
        credential)
            opts="%s"
            ;;
        config)
            case "${COMP_WORDS[2]}" in
                set-context) opts="%s" ;;
                *) opts="%s" ;;
            esac
            ;;
        completion)
            opts="%s"
            ;;
        serve)
            opts="%s"
            ;;
        status)
            opts="%s"
            ;;
        *)
            opts="%s %s"
            ;;
    esac
    COMPREPLY=( $(compgen -W "$opts" -- "$cur") )
}
complete -F _harbormaster harbormaster h10r
`, contextOpts("cluster create"), contextOpts("cluster delete"), contextOpts("cluster kubeconfig"), clusterSub,
		contextOpts("drydock install"), contextOpts("drydock info"), contextOpts("drydock delete"), drydockSub,
		contextOpts("barrelman install"), contextOpts("barrelman test"), contextOpts("barrelman delete"), barrelmanSub,
		credentialSub, contextOpts("config set-context"), contextOpts("config"), completionSub, joinWords(completionFlags["serve"]), contextOpts("status"),
		commands, topFlags)
}

func zshServeSpecs() string {
	valueFlags := map[string]bool{
		"--addr": true, "--store": true, "--data-dir": true, "--log-level": true,
		"--auth-token": true, "--auth-username": true, "--auth-password": true,
		"--quartermaster-key": true, "--quartermaster-key-file": true,
		"--oidc-issuer-url": true, "--oidc-client-id": true, "--oidc-redirect-url": true,
		"--default-role": true, "--token-role": true,
	}
	specs := make([]string, 0, len(completionFlags["serve"]))
	for _, f := range completionFlags["serve"] {
		if valueFlags[f] {
			specs = append(specs, "'"+f+": : '")
		} else {
			specs = append(specs, "'"+f+"'")
		}
	}
	return strings.Join(specs, " ")
}

func zshCompletionScript() string {
	commands := joinWords(completionCommands)
	return fmt.Sprintf(`#compdef harbormaster
# zsh completion for harbormaster (generated by `+"`harbormaster completion zsh`"+`)
_harbormaster() {
    local context state line
    _arguments -C \
        '1:command:(%s)' \
        '*::arg:->args'
    case $state in
        args)
            case ${words[1]} in
                cluster)
                    _values 'cluster subcommand' %s ;;
                drydock)
                    _values 'drydock subcommand' %s ;;
                barrelman)
                    _values 'barrelman subcommand' %s ;;
                credential)
                    _values 'credential subcommand' %s ;;
                config)
                    _values 'config subcommand' %s ;;
                completion)
                    _values 'shell' %s ;;
                serve)
                    _arguments %s ;;
                status)
                    _values 'flag' %s ;;
            esac
            ;;
    esac
}
_harbormaster "$@"
`, commands,
		contextOpts("cluster"), contextOpts("drydock"), contextOpts("barrelman"), contextOpts("credential get-token"), contextOpts("config"),
		joinWords(completionSubcommands["completion"]), zshServeSpecs(), contextOpts("status"))
}

func fishCompletionScript() string {
	var b strings.Builder
	b.WriteString("# fish completion for harbormaster (generated by `harbormaster completion fish`)\n")
	b.WriteString("complete -c harbormaster -f -n \"not __fish_seen_subcommand_from " + joinWords(completionCommands) + "\" -a \"" + joinWords(completionCommands) + "\"\n")
	b.WriteString("complete -c h10r -f -n \"not __fish_seen_subcommand_from " + joinWords(completionCommands) + "\" -a \"" + joinWords(completionCommands) + "\"\n")
	for cmd, subs := range completionSubcommands {
		cond := fmt.Sprintf("__fish_seen_subcommand_from %s; and not __fish_seen_subcommand_from %s", cmd, joinWords(subs))
		b.WriteString(fmt.Sprintf("complete -c harbormaster -f -n \"%s\" -a \"%s\"\n", cond, joinWords(subs)))
	}
	// Flags (long forms only, plus -f/-h/-v shorts where declared).
	flagContexts := []string{"serve", "cluster create", "cluster delete", "cluster kubeconfig", "drydock install", "drydock delete", "drydock remove", "barrelman install", "barrelman delete", "barrelman remove", "barrelman test", "status", "credential get-token", "config set-context", "export", "plan", "apply"}
	for _, ctx := range flagContexts {
		parts := strings.Fields(ctx)
		cond := "__fish_seen_subcommand_from " + parts[0]
		if len(parts) > 1 {
			cond += fmt.Sprintf("; and __fish_seen_subcommand_from %s", parts[1])
		}
		for _, f := range completionFlags[ctx] {
			if !strings.HasPrefix(f, "--") {
				continue
			}
			name := strings.TrimPrefix(f, "--")
			b.WriteString(fmt.Sprintf("complete -c harbormaster -n \"%s\" -l %s -r\n", cond, name))
		}
	}
	return b.String()
}

func powershellQuotedList(items []string) string {
	quoted := make([]string, len(items))
	for i, s := range items {
		quoted[i] = "'" + strings.ReplaceAll(s, "'", "''") + "'"
	}
	return strings.Join(quoted, ", ")
}

func powershellCompletionScript() string {
	allFlagsSet := map[string]bool{}
	for _, flags := range completionFlags {
		for _, f := range flags {
			allFlagsSet[f] = true
		}
	}
	allFlags := make([]string, 0, len(allFlagsSet))
	for f := range allFlagsSet {
		allFlags = append(allFlags, f)
	}
	sort.Strings(allFlags)
	return fmt.Sprintf(`# PowerShell completion for harbormaster (generated by 'harbormaster completion powershell')
Register-ArgumentCompleter -CommandName harbormaster, h10r -Native -ScriptBlock {
    param($wordToComplete, $commandAst, $cursorPosition)
    $elements = @($commandAst.CommandElements | ForEach-Object { $_.Extent.Text })
    $words = @()
    if ($elements.Count -gt 1) { $words = @($elements | Select-Object -Skip 1) }
    $commands = @(%s)
    $candidates = @()
    if ($words.Count -eq 0) {
        $candidates = $commands
    } elseif ($words.Count -eq 1 -and $words[0] -eq 'cluster') {
        $candidates = @(%s)
    } elseif ($words.Count -eq 1 -and $words[0] -eq 'drydock') {
        $candidates = @(%s)
    } elseif ($words.Count -eq 1 -and $words[0] -eq 'credential') {
        $candidates = @(%s)
    } elseif ($words.Count -eq 1 -and $words[0] -eq 'completion') {
        $candidates = @(%s)
    } elseif ($wordToComplete -like '-*') {
        $candidates = @(%s)
    } else {
        $candidates = $commands
    }
    $candidates | Where-Object { $_ -like "$wordToComplete*" } | ForEach-Object {
        [System.Management.Automation.CompletionResult]::new($_, $_, 'ParameterValue', $_)
    }
}
`, powershellQuotedList(completionCommands),
		powershellQuotedList(completionSubcommands["cluster"]),
		powershellQuotedList(completionSubcommands["drydock"]),
		powershellQuotedList(completionSubcommands["credential"]),
		powershellQuotedList(completionSubcommands["completion"]),
		powershellQuotedList(allFlags))
}
