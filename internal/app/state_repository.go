package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/roqem/konen/internal/state"
)

type stateRepository struct {
	app          *App
	dir          string
	git          string
	branch       string
	remote       string
	remoteBranch string
	head         string
}

func (a *App) stateRepository(ctx context.Context) (stateRepository, error) {
	dir, err := a.loadState()
	if err != nil {
		return stateRepository{}, err
	}
	status := a.inspectGitBackup(ctx, dir)
	if status.inspectError != nil {
		return stateRepository{}, status.inspectError
	}
	if !status.repository {
		return stateRepository{}, errors.New("o estado ainda não é um repositório Git; use `konen init --git` com a pasta do estado")
	}
	git, err := a.options.Runner.LookPath("git")
	if err != nil {
		return stateRepository{}, err
	}
	r := stateRepository{app: a, dir: dir, git: git}
	r.branch, err = r.output(ctx, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil || r.branch == "" {
		return r, errors.New("o estado precisa estar numa branch; HEAD destacado não pode ser sincronizado")
	}
	r.head, _ = r.output(ctx, "rev-parse", "--verify", "--quiet", "HEAD")
	r.remote, _ = r.output(ctx, "config", "--get", "branch."+r.branch+".remote")
	if r.remote == "" && containsString(status.remotes, "origin") {
		r.remote = "origin"
	}
	if r.remote == "." {
		return r, errors.New("a branch acompanha outra branch local; configure um remoto externo para o backup")
	}
	merge, _ := r.output(ctx, "config", "--get", "branch."+r.branch+".merge")
	r.remoteBranch = strings.TrimPrefix(merge, "refs/heads/")
	if r.remoteBranch == "" {
		r.remoteBranch = r.branch
	}
	return r, nil
}

func (r stateRepository) output(ctx context.Context, args ...string) (string, error) {
	output, err := r.app.options.Runner.OutputEnv(ctx, r.dir, []string{"GIT_OPTIONAL_LOCKS=0"}, r.git,
		append([]string{"-c", "core.fsmonitor=false"}, args...)...)
	return strings.TrimSpace(output), err
}

func (r stateRepository) run(ctx context.Context, args ...string) error {
	return r.app.options.Runner.Run(ctx, r.dir, r.git, args...)
}

func (r stateRepository) trackingRef() string {
	return "refs/remotes/" + r.remote + "/" + r.remoteBranch
}

func (r stateRepository) counts(ctx context.Context) (int, int, error) {
	output, err := r.output(ctx, "rev-list", "--left-right", "--count", "HEAD..."+r.trackingRef())
	if err != nil {
		return 0, 0, err
	}
	fields := strings.Fields(output)
	if len(fields) != 2 {
		return 0, 0, errors.New("resposta Git inválida ao comparar o estado local com o remoto")
	}
	ahead, err := strconv.Atoi(fields[0])
	if err != nil {
		return 0, 0, err
	}
	behind, err := strconv.Atoi(fields[1])
	return ahead, behind, err
}

func (r stateRepository) requireRemote() error {
	if r.remote == "" {
		return errors.New("nenhum remoto configurado; use `konen state --remote github:USUARIO/REPO` com um repositório existente e privado")
	}
	return nil
}

func (r stateRepository) network(ctx context.Context, push bool) error {
	if err := r.requireRemote(); err != nil {
		return err
	}
	args := []string{"fetch", "--no-tags", r.remote, "refs/heads/" + r.remoteBranch + ":" + r.trackingRef()}
	remoteIndex := 2
	if push {
		args = []string{"push", r.remote, "HEAD:refs/heads/" + r.remoteBranch}
		remoteIndex = 1
	}
	err := r.app.options.Runner.RunEnv(ctx, r.dir, []string{"GIT_TERMINAL_PROMPT=0"}, r.git, args...)
	if err == nil {
		return nil
	}
	remoteURL, urlErr := r.output(ctx, "remote", "get-url", r.remote)
	if urlErr != nil {
		return fmt.Errorf("não foi possível acessar o remoto; confira a rede e a autenticação: %w", err)
	}
	if strings.HasPrefix(remoteURL, "git@github.com:") {
		remoteURL = "https://github.com/" + strings.TrimPrefix(remoteURL, "git@github.com:")
	}
	source, parseErr := parseRemoteSource(remoteURL)
	if parseErr != nil || source.githubRepository == "" || !r.app.options.Interactive {
		return fmt.Errorf("falha de acesso ao remoto; o estado local foi preservado; confira a rede e as credenciais Git: %w", err)
	}
	fmt.Fprintln(r.app.options.Out, "O acesso Git falhou; verificando a conta do GitHub e tentando HTTPS assistido.")
	command, authErr := r.app.authenticateGitHub(ctx, source.githubRepository)
	if authErr != nil {
		return authErr
	}
	args[remoteIndex] = source.cloneURL
	args = append([]string{"-c", "credential.helper=", "-c", "credential.https://github.com.helper=", "-c", "credential.https://github.com.helper=" + command.credentialHelper()}, args...)
	if err := r.app.options.Runner.RunEnv(ctx, r.dir, []string{"GIT_TERMINAL_PROMPT=0"}, r.git, args...); err != nil {
		return fmt.Errorf("falha no remoto após autenticar; nenhum histórico foi sobrescrito: %w", err)
	}
	if push {
		return r.run(ctx, "update-ref", r.trackingRef(), "HEAD")
	}
	return nil
}

func (a *App) runState(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("konen state", flag.ContinueOnError)
	flags.SetOutput(a.options.Err)
	fetch := flags.Bool("fetch", false, "consulta o remoto sem alterar os arquivos locais")
	remote := flags.String("remote", "", "conecta origin a um repositório existente")
	if help, err := parseCommandFlags(flags, args); err != nil {
		return err
	} else if help {
		return nil
	}
	if flags.NArg() != 0 {
		return errors.New("uso: konen state [--fetch] [--remote ORIGEM]")
	}
	r, err := a.stateRepository(ctx)
	if err != nil {
		return err
	}
	if *remote != "" {
		source, err := parseRemoteSource(*remote)
		if err != nil {
			return err
		}
		if parsed, err := url.Parse(source.cloneURL); err == nil && (parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "") {
			return errors.New("não coloque credenciais na URL do remoto; use HTTPS assistido ou SSH")
		}
		fmt.Fprintf(a.options.Out, "Conectar origin a %s\n", source.cloneURL)
		confirmed, err := a.confirmStateAction(false, "Salvar este remoto para o estado?")
		if err != nil || !confirmed {
			return err
		}
		action := "add"
		if _, err := r.output(ctx, "remote", "get-url", "origin"); err == nil {
			action = "set-url"
		}
		if err := r.run(ctx, "remote", action, "origin", source.cloneURL); err != nil {
			return err
		}
		r, err = a.stateRepository(ctx)
		if err != nil {
			return err
		}
	}
	if *fetch {
		if err := r.network(ctx, false); err != nil {
			return err
		}
	}
	fmt.Fprintf(a.options.Out, "Estado: %s\nBranch: %s\n", r.dir, r.branch)
	if changes, err := r.output(ctx, "status", "--short", "--untracked-files=all"); err != nil {
		return err
	} else if changes != "" {
		fmt.Fprintf(a.options.Out, "Mudanças locais:\n%s\n", changes)
	} else {
		fmt.Fprintln(a.options.Out, "Mudanças locais: nenhuma.")
	}
	if r.remote == "" {
		fmt.Fprintln(a.options.Out, "Remoto: ausente; conecte com `konen state --remote github:USUARIO/REPO`.")
		return nil
	}
	fmt.Fprintf(a.options.Out, "Remoto: %s/%s\n", r.remote, r.remoteBranch)
	if ahead, behind, err := r.counts(ctx); err == nil {
		fmt.Fprintf(a.options.Out, "Commits para enviar: %d; para receber: %d.\n", ahead, behind)
	} else {
		fmt.Fprintln(a.options.Out, "Comparação remota indisponível; consulte com `konen state --fetch`.")
	}
	if !*fetch {
		fmt.Fprintln(a.options.Out, "Comparação baseada na última consulta; `--fetch` atualiza os dados da rede.")
	}
	fmt.Fprintln(a.options.Out, "Salvar e enviar: konen backup\nReceber e aplicar: konen sync")
	return nil
}

func (a *App) confirmStateAction(yes bool, message string) (bool, error) {
	if yes {
		return true, nil
	}
	if !a.options.Interactive {
		return false, errors.New("esta ação precisa de um terminal interativo; use --yes somente após revisar")
	}
	confirmed, err := a.options.Prompter.Confirm(message)
	if err == nil && !confirmed {
		fmt.Fprintln(a.options.Out, "Operação cancelada.")
	}
	return confirmed, err
}

func (a *App) runSync(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("konen sync", flag.ContinueOnError)
	flags.SetOutput(a.options.Err)
	yes := flags.Bool("yes", false, "confirma a atualização, confiança e aplicação")
	dryRun := flags.Bool("dry-run", false, "busca e mostra mudanças sem alterar arquivos ou executar mise")
	var only commaListFlag
	flags.Var(&only, "only", "limita as etapas aplicadas")
	if help, err := parseCommandFlags(flags, args); err != nil {
		return err
	} else if help {
		return nil
	}
	if flags.NArg() != 0 || (*yes && *dryRun) {
		return errors.New("uso: konen sync [--dry-run | --yes] [--only ETAPAS]")
	}
	if err := validateApplyParts(only); err != nil {
		return err
	}
	if !a.options.Interactive && !*yes && !*dryRun {
		return errors.New("revise com `konen sync --dry-run` ou confirme com --yes")
	}
	r, err := a.stateRepository(ctx)
	if err != nil {
		return err
	}
	if r.head == "" {
		return errors.New("crie o primeiro backup com `konen backup` antes de sincronizar")
	}
	if changes, err := r.output(ctx, "status", "--porcelain=v1", "--untracked-files=all"); err != nil {
		return err
	} else if changes != "" {
		return errors.New("há alterações locais na receita; elas foram preservadas. Revise com `konen state` e salve com `konen backup` antes de sincronizar")
	}
	if err := r.network(ctx, false); err != nil {
		return err
	}
	ahead, behind, err := r.counts(ctx)
	if err != nil {
		return err
	}
	if ahead > 0 && behind > 0 {
		return errors.New("as duas máquinas têm commits diferentes; sincronização interrompida sem merge, reset ou descarte. Resolva a divergência no Git")
	}
	target := r.head
	if behind > 0 {
		target, err = r.output(ctx, "rev-parse", r.trackingRef())
		if err != nil {
			return err
		}
		fmt.Fprintf(a.options.Out, "Receber %d commit(s):\n", behind)
		diff, err := r.output(ctx, "diff", "--no-ext-diff", "--no-textconv", r.head, target, "--")
		if err != nil {
			return err
		}
		if backupSecretPattern.MatchString(diff) {
			return errors.New("possível segredo no diff recebido; o conteúdo não foi exibido nem aplicado")
		}
		fmt.Fprintln(a.options.Out, diff)
	} else {
		fmt.Fprintln(a.options.Out, "Receita local atualizada em relação ao remoto.")
	}
	trusted, err := a.stateTrust().IsTrusted(r.dir)
	if err != nil {
		return err
	}
	if !trusted {
		_, _, files, err := state.ExecutionDigest(r.dir)
		if err != nil {
			return err
		}
		fmt.Fprintln(a.options.Out, "Estado ainda não aprovado nesta máquina. Revise também o conteúdo local:")
		for _, file := range files {
			contents, err := os.ReadFile(filepath.Join(r.dir, file))
			if err != nil {
				return err
			}
			if backupSecretPattern.Match(contents) {
				return fmt.Errorf("possível segredo em %s; conteúdo não exibido nem aprovado", file)
			}
			fmt.Fprintf(a.options.Out, "\n--- %s ---\n%s\n", file, contents)
		}
	}
	if *dryRun {
		fmt.Fprintln(a.options.Out, "Prévia concluída. Apenas as referências remotas foram consultadas; arquivos, confiança e máquina não foram alterados.")
		return nil
	}
	confirmed, err := a.confirmStateAction(*yes, "Atualizar a receita, aprovar o conteúdo revisado e mostrar o plano de aplicação?")
	if err != nil || !confirmed {
		return err
	}
	head, err := r.output(ctx, "rev-parse", "HEAD")
	if err != nil || head != r.head {
		return errors.New("o estado mudou durante a revisão; execute `konen sync` novamente")
	}
	if changes, err := r.output(ctx, "status", "--porcelain=v1", "--untracked-files=all"); err != nil || changes != "" {
		return errors.New("os arquivos mudaram durante a revisão; nenhuma nova aprovação foi registrada")
	}
	if behind > 0 {
		if err := r.run(ctx, "-c", "core.hooksPath=/dev/null", "merge", "--ff-only", target); err != nil {
			return fmt.Errorf("a atualização não pôde avançar sem conflitos; alterações locais foram preservadas: %w", err)
		}
	}
	if changes, err := r.output(ctx, "status", "--porcelain=v1", "--untracked-files=all"); err != nil || changes != "" {
		return errors.New("os arquivos mudaram durante a atualização; revise antes de executar `konen trust`")
	}
	if err := a.runTrust(ctx, nil); err != nil {
		return err
	}
	applyArgs := []string{}
	if len(only) > 0 {
		applyArgs = append(applyArgs, "--only", strings.Join(only, ","))
	}
	if err := a.runApply(ctx, append([]string{"--dry-run"}, applyArgs...), "plan"); err != nil {
		return err
	}
	if *yes {
		applyArgs = append(applyArgs, "--yes")
	}
	return a.runApply(ctx, applyArgs, "apply")
}
