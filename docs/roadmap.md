# Roadmap

Este roadmap registra direção e critérios de conclusão, não datas. Enquanto o
Konen estiver em alpha, a ordem pode mudar conforme os testes em máquinas reais
revelarem problemas mais importantes.

## Princípios

- manter mise e formatos conhecidos como fonte da verdade;
- oferecer um caminho guiado sem esconder os arquivos gerados;
- mostrar comandos e mudanças antes de executá-los;
- preservar a possibilidade de editar tudo manualmente;
- não guardar credenciais; commits e pushes somente pelo backup explícito,
  com revisão e confirmação;
- adicionar abstrações somente para problemas observados no uso real.

## Fundação — concluída

A primeira fundação pública já cobre:

- instalação sem root, checksums, releases e CI;
- criação ou clone de um estado em qualquer pasta;
- autenticação assistida para estados privados no GitHub;
- confiança local sensível ao conteúdo executável;
- status, plano, diff e aplicação delegados ao mise;
- pacotes, ferramentas, repositórios, dotfiles e tarefas pessoais;
- comandos pessoais versionados;
- projetos aprovados e abertos em abas do Kitty;
- menu, autocomplete e diagnóstico;
- bootstrap completo e reaplicação idempotente numa VM Ubuntu 26.04 limpa.
- isolamento do estado ativo nas operações do mise e seleção de etapas por
  checkboxes ou `--only`.

## Marco 1 — edição guiada do estado

Objetivo: permitir que alguém monte seu primeiro estado sem precisar conhecer
TOML, mantendo o `mise.toml` resultante simples e totalmente editável.

- [x] adicionar ferramentas pelo menu, com diff e confirmação;
- [x] adicionar pacotes do sistema e repositórios pelo menu;
- [x] explicar versão, plataforma e gerenciador antes de gravar;
- [x] reutilizar o fluxo existente para capturar dotfiles;
- [x] criar ou importar um comando pessoal em `scripts/bin`;
- [x] criar o esqueleto de um instalador e selecioná-lo no `bootstrap`, sem gerar
  comandos de instalação não revisados;
- [x] mostrar o diff do arquivo que será alterado;
- [x] atualizar a confiança após uma mutação feita pelo assistente;
- [x] orientar a criação do primeiro commit e avisar quando o estado ainda não tem
  remoto, sem fazer commit ou push automaticamente.

Critério de conclusão: uma pessoa iniciante consegue adicionar uma ferramenta,
um pacote, um dotfile e um comando pessoal pelo menu, revisar o plano, aplicar e
restaurar o mesmo estado em outra máquina. O resultado continua sendo estado
nativo do mise, sem manifesto paralelo do Konen.

## Marco 2 — rotina diária e evolução

Objetivo: tornar manutenção e atualização tão claras quanto o primeiro uso.

- [x] resumir ao final do `apply` o que mudou e quais ações manuais restaram;
- [x] distinguir melhor recursos convergidos de tarefas idempotentes sempre
  selecionadas;
- [x] oferecer filtros de status para itens ausentes, diferentes ou por categoria;
- [x] projetar atualização explícita do Konen e do mise, com versão e plano
  visíveis;
- [x] definir migrações explícitas para os formatos próprios do Konen, sem
  versionar ou reescrever o `mise.toml` nativo;
- [x] modelar ações nomeadas de projeto, como preparar, testar, abrir console ou
  gerar cobertura, sem transformá-las em funções escondidas do Konen;
- [x] permitir que abas reutilizem essas ações em vez de duplicar comandos longos;
- [x] voltar ao shell após encerrar o comando de uma aba, com fechamento
  automático somente quando configurado explicitamente;
- [x] reunir abertura, edição direta e ordenação de abas no gerenciador de projetos;
- [x] listar tarefas nativas do mise e editá-las pelo Neovim com revisão do diff.
- [x] consultar mudanças locais e remotas com `konen state`;
- [x] capturar configurações e criar/enviar um backup com revisão explícita;
- [x] buscar e aplicar a receita com `konen sync`, preservando conflitos.

Os fluxos de estado, backup e sincronização estão disponíveis na alpha.26.
Um helper opcional de SSH continua em avaliação; o login HTTPS assistido é o
caminho inicial para estados privados no GitHub. Não copiar chaves privadas
nem criar outra identidade implicitamente.

Essas melhorias estão disponíveis na alpha.24; a versão instalável e as
instruções de atualização estão no [README](../README.md#código-em-desenvolvimento-e-versão-publicada).

Critério de conclusão: o usuário entende o resultado de cada aplicação, atualiza
o produto conscientemente e mantém rotinas de projeto no estado central sem
depender de aliases obscuros.

## Marco 3 — beta pública

Objetivo: estabilizar o contrato antes de ampliar distribuição e integrações.

- [x] automatizar um smoke test público em ambiente Linux descartável;
- [x] manter a qualificação manual com um estado privado representativo;
- [x] testar instalação, atualização, interrupção de rede e reaplicação;
- [x] revisar mensagens e documentação com linguagem direta e natural;
- [x] documentar plataformas suportadas e limites conhecidos;
- [x] definir política de compatibilidade e migração de versões;
- [x] comprovar que um estado criado numa alpha pode ser atualizado e migrado
  sem reconstrução manual;
- publicar a primeira beta somente depois da revisão final do código, da
  documentação e do histórico público.

Depois da beta, entram em avaliação pacote `.deb`, repositório APT assinado,
outros terminais e perfis de máquina. O onboarding poderá apresentar checkboxes
para perfis declarados pelo próprio estado — por exemplo base, terminal, editor,
trabalho ou desenvolvimento de jogos — e mostrar o plano resultante antes de
aplicar. Editores e terminais alternativos devem ser opções explícitas, sem o
Konen presumir que todos querem Neovim, Kitty, VS Code ou Terminator e sem criar
um catálogo hard-coded no núcleo. Esses itens não devem atrasar a estabilização
do fluxo central.
