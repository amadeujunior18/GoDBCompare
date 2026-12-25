# godbcompare

Compara o schema de dois bancos Firebird 2.5 (**master** e **target**) e atualiza a estrutura do target para bater com a do master: tabelas, campos (incluindo a **ordem exata** das colunas), generators, índices, constraints (PK/UNIQUE/FOREIGN KEY/CHECK), triggers, stored procedures, domains e views.

**Nunca faz DROP.** Só adiciona e atualiza (`CREATE`, `ALTER TABLE ADD`, `CREATE OR ALTER` em triggers/procedures/views). Mudanças ambíguas ou arriscadas (ex: mudança de tipo de coluna que pode perder dado) são puladas e reportadas como aviso, nunca aplicadas às cegas.

## Pré-requisitos

- Go 1.24+ com cgo habilitado.
- Firebird 2.5 Client SDK instalado (`ibase.h`, `fbclient.dll`/`fbclient_ms.lib`) — por padrão o build assume `C:\Program Files\Firebird\Firebird_2_5`.
- Um compilador C compatível com MinGW/GNU `ld` (ex: LLVM-MinGW). O `.lib` que vem com o Firebird (`fbclient_ms.lib`) é formato MSVC e **não linka direto** com toolchains MinGW.

### Gerando o import lib do fbclient para MinGW

Já existe um `libfbclient.a` gerado em `internal/fbclient/lib/windows_amd64/`. Se precisar regenerar (outra máquina, outra versão da DLL):

```
gendef fbclient.dll
x86_64-w64-mingw32-dlltool -d fbclient.def -l libfbclient.a -D fbclient.dll
```

Copie o `libfbclient.a` resultante para `internal/fbclient/lib/windows_amd64/`.

## Build

```
set CGO_ENABLED=1
set CC=<caminho para gcc.exe do seu toolchain MinGW>
go build -o build/godbcompare.exe ./cmd/godbcompare
```

## Uso

```
godbcompare -master="C:/dados/master.fdb" -target="C:/dados/target.fdb"
```

Usuário e senha assumem o padrão Firebird (`SYSDBA`/`masterkey`) quando as flags não são informadas — só precisa passá-las se as credenciais forem outras:

```
godbcompare -master="C:/dados/master.fdb" -master-user=OUTRO -master-password=segredo ^
            -target="C:/dados/target.fdb" -target-user=OUTRO -target-password=segredo
```

Flags principais:

| Flag | Descrição |
|---|---|
| `-master`, `-target` | String de conexão Firebird (`caminho` local ou `host/porta:caminho`) |
| `-master-user`, `-target-user` | Usuário (padrão `SYSDBA`) |
| `-master-password`, `-target-password` | Senha (padrão `masterkey`) |
| `-master-role`, `-target-role` | SQL role (opcional) |
| `-charset` | Charset de conexão assumido (padrão `WIN1252`) |
| `-dry-run` | Só calcula e imprime o plano, não aplica nada no target |
| `-skip-row-count-check` | Desliga a checagem de contagem de registros antes/depois (ver abaixo) |
| `-log-level` | `debug`\|`info`\|`warn`\|`error` (padrão `info`) |
| `-log-format` | `text`\|`json` |

Sempre rode com `-dry-run` primeiro para revisar o plano antes de aplicar de fato.

### Checagem de contagem de registros (rede de segurança)

Antes de aplicar qualquer mudança, o `Sync`/modo real do CLI conta quantas linhas cada tabela do **target** tem (`SELECT COUNT(*)`); depois de aplicar, conta de novo e compara. Se alguma tabela tiver menos linhas depois do que tinha antes, isso aparece destacado na saída (`*** DATA LOSS DETECTED ***`) e o processo termina com código de saída `1` — mesmo que nenhum statement tenha dado erro. Essa é uma checagem extra de confiança: a ferramenta já nunca faz `DROP`/`DELETE` por design, então esperar um resultado assim é o esperado, mas fica registrado e auditável.

Isso custa um `COUNT(*)` (full scan) por tabela, duas vezes. Em bancos grandes, isso pode somar um tempo perceptível — use `-skip-row-count-check` (ou `CompareOptions.SkipRowCountCheck` na biblioteca) para desligar quando não precisar. Só se aplica ao modo real (`Sync`); `-dry-run` (`Compare`) nunca é afetado, já que nada é executado no target.

## Como biblioteca Go

```go
import "godbcompare/pkg/godbcompare"

plan, err := godbcompare.Compare(ctx, master, target, godbcompare.CompareOptions{})
// ou, para aplicar direto:
result, err := godbcompare.Sync(ctx, master, target, godbcompare.CompareOptions{})
```

## Limitações conhecidas

- **Triggers multi-evento** (ex: `BEFORE INSERT OR UPDATE`) não são criados/atualizados automaticamente — o cabeçalho exato não é reconstruído a partir do `RDB$TRIGGER_TYPE` nesse caso (só o encoding de evento único, 1–6, é decodificado com segurança). Aparecem como aviso.
- **Procedures com assinatura alterada** (parâmetros diferentes) não são atualizadas — só o corpo (`CREATE OR ALTER`) quando a assinatura é idêntica.
- **NUMERIC vs DECIMAL**: o Firebird distingue os dois via `RDB$FIELD_SUB_TYPE` (1=NUMERIC, 2=DECIMAL) nas colunas numéricas com escala. O gerador de DDL sempre emite `NUMERIC(p,s)` ao criar algo novo.
- **Coluna já existente com tipo diferente**: se a tabela do target **não tem nenhuma linha**, a ferramenta corrige o tipo automaticamente (`ALTER TABLE ... ALTER COLUMN ... TYPE ...`) em vez de só avisar — não há dado para perder. Duas exceções que continuam **sempre** como aviso, mesmo em tabela vazia:
  - mudar de `NULL` para `NOT NULL` (Firebird 2.5 não tem DDL limpo pra isso, só chegou em versões mais novas);
  - trocar entre categorias de tipo incompatíveis (ex: texto ↔ numérico) — o próprio Firebird recusa esse `ALTER COLUMN TYPE` independente de ter dado ou não.
  Se a tabela já tem linhas, qualquer mudança que não seja um alargamento seguro continua só como aviso, nunca aplicada.
- **Sem filtro por tipo de objeto** (`-only=tabelas,triggers,...`) nesta versão — sempre compara tudo.
- **Generators**: só cria os que faltam no target; nunca ajusta o valor de um generator já existente (mesmo que o valor atual no master seja maior).
- Charset da conexão assumido como `WIN1252` por padrão (ajustável via `-charset`); colunas com charset diferente do assumido podem não decodificar texto corretamente em casos raros de bases multi-charset.
- **`DEFAULT` de coluna divergente** (mesmo tipo, valor padrão diferente) vira aviso — nunca é aplicado automaticamente (não há `ALTER COLUMN SET DEFAULT` limpo pré-Firebird-3 sem mexer direto em tabela de sistema, o que este projeto evita).
- **Views**: como não guardam dado, são recriadas via `DROP VIEW` + `CREATE VIEW` (não `CREATE OR ALTER`) sempre que já existem no target. Quando o corpo é um `SELECT * FROM tabela` simples, a lista de colunas explícita da view é usada no lugar do `*` — isso evita o erro "number of columns does not match select list" que acontece quando a tabela ganhou uma coluna depois que a view foi criada originalmente (isso pode acontecer até recriando a view num clone do próprio master, já que o Firebird resolve `*` na hora da criação, não guarda quais colunas ele pegou originalmente).
- **Trigger de banco (database-level)**, sem tabela associada (`RDB$RELATION_NAME` nulo) — fora de escopo, nunca lido nem sincronizado.
- **Ordem das colunas (`RDB$FIELD_POSITION`)**: sincronizada para bater exatamente com a ordem do master — importante porque SQL legado que não nomeia colunas (`INSERT ... VALUES (...)`, `SELECT *` posicional) depende disso. Como o Firebird não tem DDL para reordenar uma coluna existente, isso é feito via `UPDATE RDB$RELATION_FIELDS SET RDB$FIELD_POSITION=...` direto na tabela de sistema (só reordena, nunca mexe em dado). Colunas que só existem no target (legado, nunca removidas) ficam depois de todas as colunas do master, mantendo a ordem relativa entre si.
