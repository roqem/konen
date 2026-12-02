package app

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/roqem/konen/internal/ui"
)

type dotfileCapture struct {
	source string
	target string
	before []byte
	after  []byte
	mode   fs.FileMode
	exists bool
}

var backupSecretPattern = regexp.MustCompile(`-----BEGIN (?:OPENSSH |RSA |EC |DSA )?PRIVATE KEY-----|gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{30,}|AKIA[A-Z0-9]{16}|sk-[A-Za-z0-9_-]{24,}`)

func blockedBackupPath(path string) bool {
	path = filepath.ToSlash(path)
	for _, part := range strings.Split(path, "/") {
		if part == ".git" || part == ".ssh" || part == "secrets" || part == ".env" || strings.HasPrefix(part, ".env.") {
			return true
		}
	}
	base := filepath.Base(path)
	return strings.HasSuffix(base, ".pem") || strings.HasSuffix(base, ".key") ||
		strings.Contains(base, ".sqlite") || base == ".git-credentials" || base == ".netrc" ||
		strings.HasSuffix(path, ".claude/.credentials.json") || strings.HasSuffix(path, ".claude/settings.local.json") ||
		strings.HasSuffix(path, ".codex/auth.json") || strings.HasSuffix(path, ".codex/history.jsonl") ||
		strings.HasSuffix(path, ".config/gh/hosts.yml") || strings.HasSuffix(path, ".aws/credentials") ||
		strings.HasSuffix(path, ".kube/config") || base == ".npmrc" || base == ".pypirc"
}

func plainBackupPath(root, path string) error {
	relative, err := filepath.Rel(root, path)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return fmt.Errorf("caminho fora da raiz permitida: %s", path)
	}
	current := root
	for _, part := range strings.Split(relative, string(filepath.Separator)) {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("o backup não segue links simbólicos: %s", current)
		}
	}
	return nil
}

func (a *App) copyDotfileCaptures(ctx context.Context, r stateRepository) ([]dotfileCapture, error) {
	contents, err := os.ReadFile(filepath.Join(r.dir, "mise.toml"))
	if err != nil {
		return nil, err
	}
	var config struct {
		Settings struct {
			Dotfiles struct {
				Root        string `toml:"root"`
				DefaultMode string `toml:"default_mode"`
			} `toml:"dotfiles"`
		} `toml:"settings"`
		Dotfiles map[string]any `toml:"dotfiles"`
	}
	if err := toml.Unmarshal(contents, &config); err != nil {
		return nil, err
	}
	root := config.Settings.Dotfiles.Root
	if root == "" {
		root = "."
	}
	if filepath.IsAbs(root) || strings.Contains(root, "{{") {
		return nil, errors.New("o backup requer settings.dotfiles.root relativo à pasta de estado")
	}
	root = filepath.Join(r.dir, root)
	if err := plainBackupPath(r.dir, root); err != nil {
		return nil, err
	}
	var captures []dotfileCapture
	seen := map[string]bool{}
	total := 0
	for _, target := range sortedMapKeys(config.Dotfiles) {
		options, ok := config.Dotfiles[target].(map[string]any)
		if !ok {
			return nil, fmt.Errorf("dotfile %s precisa de uma tabela com modo e origem para captura", target)
		}
		mode, _ := options["mode"].(string)
		if mode == "" {
			mode = config.Settings.Dotfiles.DefaultMode
		}
		if mode != "copy" {
			continue
		}
		if !strings.HasPrefix(target, "~/") || strings.Contains(target, "{{") {
			return nil, fmt.Errorf("a captura automática aceita destinos relativos a ~/: %s", target)
		}
		live := filepath.Join(a.options.HomeDir, strings.TrimPrefix(target, "~/"))
		if err := plainBackupPath(a.options.HomeDir, live); err != nil {
			return nil, err
		}
		if err := a.validateDotfileTarget(live); err != nil {
			return nil, err
		}
		source, _ := options["source"].(string)
		if source == "" {
			source = strings.TrimPrefix(target, "~/")
		}
		if filepath.IsAbs(source) || strings.Contains(source, "{{") {
			return nil, fmt.Errorf("origem de dotfile não portátil: %s", source)
		}
		saved := filepath.Join(root, source)
		if err := plainBackupPath(root, saved); err != nil {
			return nil, err
		}
		info, err := os.Stat(live)
		if errors.Is(err, fs.ErrNotExist) {
			fmt.Fprintf(a.options.Out, "Ausente nesta máquina, cópia preservada: %s\n", target)
			continue
		}
		if err != nil {
			return nil, err
		}
		collect := func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			relative, err := filepath.Rel(live, path)
			if err != nil {
				return err
			}
			destination := saved
			if relative != "." {
				destination = filepath.Join(saved, relative)
			}
			repoPath, err := filepath.Rel(r.dir, destination)
			if err != nil {
				return err
			}
			if blockedBackupPath(repoPath) {
				if entry.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if entry.Type()&os.ModeSymlink != 0 {
				return fmt.Errorf("link simbólico dentro de um dotfile copy: %s", path)
			}
			if entry.IsDir() {
				return nil
			}
			if ignored, _ := r.output(ctx, "check-ignore", "--no-index", "--", repoPath); ignored != "" {
				return nil
			}
			if err := plainBackupPath(root, destination); err != nil {
				return err
			}
			fileInfo, err := entry.Info()
			if err != nil {
				return err
			}
			if !fileInfo.Mode().IsRegular() || fileInfo.Size() > 8<<20 {
				return fmt.Errorf("arquivo especial ou maior que 8 MiB não capturado: %s", path)
			}
			after, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			total += len(after)
			if total > 64<<20 {
				return errors.New("dotfiles excedem 64 MiB; selecione configurações menores no estado")
			}
			if backupSecretPattern.Match(after) {
				return fmt.Errorf("possível segredo em %s; remova a credencial antes de capturar", target)
			}
			before, err := os.ReadFile(destination)
			exists := err == nil
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			if backupSecretPattern.Match(before) {
				return fmt.Errorf("possível segredo na fonte %s; revise-o antes de exibir o diff", repoPath)
			}
			if seen[destination] {
				return fmt.Errorf("origem compartilhada por dotfiles: %s; escolha origens distintas", destination)
			}
			seen[destination] = true
			sameMode := false
			if beforeInfo, err := os.Stat(destination); err == nil {
				sameMode = beforeInfo.Mode().Perm() == fileInfo.Mode().Perm()
			}
			if !exists || !bytes.Equal(before, after) || !sameMode {
				captures = append(captures, dotfileCapture{source: path, target: destination, before: before, after: after, mode: fileInfo.Mode().Perm(), exists: exists})
			}
			return nil
		}
		if info.IsDir() {
			err = filepath.WalkDir(live, collect)
		} else {
			err = collect(live, fs.FileInfoToDirEntry(info), nil)
		}
		if err != nil {
			return nil, err
		}
	}
	sort.Slice(captures, func(i, j int) bool { return captures[i].target < captures[j].target })
	return captures, nil
}

func sortedMapKeys(values map[string]any) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func (a *App) runBackup(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("konen backup", flag.ContinueOnError)
	flags.SetOutput(a.options.Err)
	yes := flags.Bool("yes", false, "confirma captura, commit e envio após revisão prévia")
	dryRun := flags.Bool("dry-run", false, "mostra as diferenças sem copiar, criar commit ou enviar")
	local := flags.Bool("local", false, "cria apenas o commit local, sem enviar")
	message := flags.String("message", "Atualiza backup do ambiente", "mensagem do commit")
	if help, err := parseCommandFlags(flags, args); err != nil {
		return err
	} else if help {
		return nil
	}
	if flags.NArg() != 0 || (*dryRun && *yes) || strings.TrimSpace(*message) == "" {
		return errors.New("uso: konen backup [--dry-run | --yes] [--local] [--message TEXTO]")
	}
	if !a.options.Interactive && !*yes && !*dryRun {
		return errors.New("revise com `konen backup --dry-run` ou confirme com --yes")
	}
	r, err := a.stateRepository(ctx)
	if err != nil {
		return err
	}
	if !*local {
		if err := r.requireRemote(); err != nil {
			return err
		}
	}
	if staged, err := r.output(ctx, "diff", "--cached", "--name-only"); err != nil {
		return err
	} else if staged != "" {
		return errors.New("há arquivos já preparados no index do Git; conclua ou desfaça essa seleção antes do backup")
	}
	captures, err := a.copyDotfileCaptures(ctx, r)
	if err != nil {
		return err
	}
	for _, capture := range captures {
		relative, _ := filepath.Rel(r.dir, capture.target)
		fmt.Fprint(a.options.Out, ui.RenderDiff(relative, string(capture.before), string(capture.after)))
	}
	if len(captures) > 0 && !*dryRun {
		confirmed, err := a.confirmStateAction(*yes, "Copiar estas configurações atuais para a receita? Arquivos ausentes e fontes de templates serão preservados.")
		if err != nil || !confirmed {
			return err
		}
		for _, capture := range captures {
			current, err := os.ReadFile(capture.source)
			if err != nil || !bytes.Equal(current, capture.after) {
				return errors.New("uma configuração mudou durante a revisão; execute o backup novamente")
			}
			current, err = os.ReadFile(capture.target)
			if (capture.exists && (err != nil || !bytes.Equal(current, capture.before))) || (!capture.exists && !errors.Is(err, fs.ErrNotExist)) {
				return errors.New("uma fonte do estado mudou durante a revisão; execute o backup novamente")
			}
		}
		for _, capture := range captures {
			if err := os.MkdirAll(filepath.Dir(capture.target), 0o700); err != nil {
				return err
			}
			if err := writeBackupFile(capture.target, capture.after, capture.mode); err != nil {
				return err
			}
		}
		fmt.Fprintln(a.options.Out, "Configurações copiadas para a receita; ainda sem commit ou envio.")
	}
	paths, err := r.output(ctx, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return err
	}
	for _, path := range strings.Split(paths, "\x00") {
		if path == "" {
			continue
		}
		if blockedBackupPath(path) {
			return fmt.Errorf("arquivo sensível não permitido no backup: %s; remova-o do versionamento", path)
		}
		full := filepath.Join(r.dir, path)
		if err := plainBackupPath(r.dir, full); err != nil {
			return err
		}
		info, err := os.Lstat(full)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() > 8<<20 {
			return fmt.Errorf("arquivo especial ou maior que 8 MiB no estado: %s", path)
		}
		contents, err := os.ReadFile(full)
		if err != nil {
			return err
		}
		if backupSecretPattern.Match(contents) {
			return fmt.Errorf("possível segredo em %s; nenhum commit ou envio foi feito", path)
		}
	}
	temporary, err := os.MkdirTemp("", "konen-backup-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temporary)
	environment := []string{"GIT_INDEX_FILE=" + filepath.Join(temporary, "index")}
	index := func(args ...string) (string, error) {
		output, err := a.options.Runner.OutputEnv(ctx, r.dir, environment, r.git, args...)
		return strings.TrimSpace(output), err
	}
	base := "--empty"
	if r.head != "" {
		base = r.head
	}
	if _, err := index("read-tree", base); err != nil {
		return err
	}
	if _, err := index("add", "-A", "--", "."); err != nil {
		return err
	}
	diff, err := index("diff", "--cached", "--no-ext-diff", "--no-textconv")
	if err != nil {
		return err
	}
	if backupSecretPattern.MatchString(diff) {
		return errors.New("possível segredo no diff ou no histórico local; o conteúdo não foi exibido e nenhum commit ou envio foi feito")
	}
	fmt.Fprintln(a.options.Out, diff)
	if *dryRun {
		fmt.Fprintln(a.options.Out, "Prévia concluída: diferenças de captura acima e mudanças Git atuais; nenhum arquivo, index, commit ou remoto alterado.")
		return nil
	}
	tree, err := index("write-tree")
	if err != nil {
		return err
	}
	confirmation := "Criar o commit revisado e enviar ao remoto?"
	if *local {
		confirmation = "Criar o commit revisado apenas nesta máquina?"
	}
	if diff == "" {
		if *local {
			fmt.Fprintln(a.options.Out, "Nenhuma mudança para salvar.")
			return nil
		}
		fmt.Fprintln(a.options.Out, "Sem mudanças locais; será tentado o envio dos commits existentes.")
	}
	if !*local && r.head != "" {
		if pending, err := r.output(ctx, "log", "--oneline", "-20", r.trackingRef()+"..HEAD"); err == nil && pending != "" {
			if backupSecretPattern.MatchString(pending) {
				return errors.New("possível segredo numa mensagem de commit; envio interrompido")
			}
			fmt.Fprintf(a.options.Out, "Commits locais existentes para enviar (até 20):\n%s\n", pending)
		}
	}
	confirmed, err := a.confirmStateAction(*yes, confirmation)
	if err != nil || !confirmed {
		return err
	}
	currentHead, _ := r.output(ctx, "rev-parse", "--verify", "--quiet", "HEAD")
	staged, stageErr := r.output(ctx, "diff", "--cached", "--name-only")
	if currentHead != r.head || stageErr != nil || staged != "" {
		return errors.New("o histórico ou index mudou durante a revisão; repita o backup")
	}
	if _, err := index("add", "-A", "--", "."); err != nil {
		return err
	}
	currentTree, err := index("write-tree")
	if err != nil || currentTree != tree {
		return errors.New("os arquivos mudaram durante a revisão; nenhum commit ou envio foi feito")
	}
	if diff != "" {
		if err := r.run(ctx, "add", "-A", "--", "."); err != nil {
			return err
		}
		stagedTree, err := r.output(ctx, "write-tree")
		if err != nil || stagedTree != tree {
			return errors.New("os arquivos mudaram ao preparar o commit; revise o index com `konen state`")
		}
		if err := r.run(ctx, "commit", "-m", *message); err != nil {
			return fmt.Errorf("commit não concluído; configurações capturadas preservadas na receita: %w", err)
		}
		committedTree, err := r.output(ctx, "rev-parse", "HEAD^{tree}")
		if err != nil || committedTree != tree {
			return errors.New("o commit difere da revisão, possivelmente por um hook; confira-o antes de enviar")
		}
	}
	if !*local {
		if err := r.network(ctx, true); err != nil {
			return fmt.Errorf("o backup local foi preservado, mas o envio falhou; corrija o acesso e repita `konen backup`: %w", err)
		}
		fmt.Fprintln(a.options.Out, "Backup salvo e enviado ao remoto.")
	} else {
		fmt.Fprintln(a.options.Out, "Backup salvo apenas no Git local.")
	}
	return nil
}

func writeBackupFile(path string, contents []byte, mode fs.FileMode) error {
	temporary, err := os.CreateTemp(filepath.Dir(path), ".konen-capture-*")
	if err != nil {
		return err
	}
	defer os.Remove(temporary.Name())
	if err := temporary.Chmod(mode); err != nil {
		temporary.Close()
		return err
	}
	if _, err := temporary.Write(contents); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	return os.Rename(temporary.Name(), path)
}
