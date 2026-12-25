# godbcompare

Biblioteca Go (**Pure Go no Windows**, sem necessidade de `CGO` ou compilador C/MinGW) para comparar e sincronizar a estrutura de metadados de dois bancos **Firebird 2.5** (**master** e **target**).

O entregável principal é o pacote [`pkg/godbcompare`](pkg/godbcompare), projetado para ser importado diretamente por aplicações/atualizadores; [`cmd/godbcompare`](cmd/godbcompare) é o CLI de referência que demonstra o consumo da biblioteca.

## Recursos Suportados

- **Objetos globais**: `ROLE`s, `UDF`s (`DECLARE EXTERNAL FUNCTION`, incluindo `CSTRING` e `FREE_IT`), `DOMAIN`s, `GENERATOR`s e `EXCEPTION`s.
- **Tabelas e Colunas**: criação de tabelas e colunas, alargamento seguro de tipos (incluindo `CHAR(n) -> VARCHAR(m)` com `m >= n`, `SMALLINT -> INTEGER -> BIGINT` e `NUMERIC <-> DECIMAL`), colunas `COMPUTED BY` (criação e alteração de expressão), `COLLATE`, `DEFAULT` (`RDB$DEFAULT_SOURCE`), descrições (`RDB$DESCRIPTION`), nulabilidade (`NOT NULL` com verificação prévia de valores `NULL` reais para nunca corromper backups `gbak`) e **ordem exata das colunas** (`RDB$FIELD_POSITION`).
- **Índices e Constraints**: `INDEX` (simples, descendente, por expressão e recriação de não-únicos divergentes), `PRIMARY KEY`, `UNIQUE`, `FOREIGN KEY` (com regras `ON UPDATE`/`ON DELETE`) e `CHECK`.
- **Objetos programáveis**: `PROCEDURE`s (com geração automática de *stubs* para resolver chamadas circulares e mudanças de assinatura), `VIEW`s (com reescrita qualificada de `SELECT *` e restauração fiel de `RDB$VIEW_SOURCE`) e `TRIGGER`s (simples, multi-evento `BEFORE/AFTER INSERT OR UPDATE OR DELETE` e triggers de banco `ON CONNECT`/`ON DISCONNECT`/`ON TRANSACTION`).
- **Privilégios**: `GRANT` e `REVOKE` em tabelas, views, procedures e roles (incluindo permissões por coluna, `TO PROCEDURE`/`TRIGGER`/`VIEW` e `WITH GRANT OPTION`).
- **Transações Seguras para Produção**: leituras de schema e contagens `COUNT(*)` usam transações **Read-Only MVCC** (`isc_tpb_read + isc_tpb_concurrency`) em lote (sem `N+1 queries`), nunca bloqueando terminais ERP ativos. Transações de DDL possuem `lock_timeout` configurável.

## Políticas de Remoção de Órfãos (`DropPolicy`)

A biblioteca oferece três políticas explícitas em `CompareOptions.DropPolicy`:

| Política | Flag CLI (`-drop-policy`) | Comportamento |
|---|---|---|
| `DropPolicyMirrorMaster` *(padrão)* | `mirror` | Espelha o master integralmente, removendo objetos órfãos do target (incluindo tabelas órfãs mesmo que contenham linhas — sinalizado pela rede de segurança de `RowCountDrops`). |
| `DropPolicyMirrorSafe` | `safe` | Remove objetos sem dados órfãos (views, triggers, procedures, índices, constraints, grants) e remove tabelas órfãs **apenas se estiverem vazias** (`IsEmpty`), emitindo `Warning` para tabelas com dados. |
| `DropPolicyAdditiveOnly` | `additive` | Modo estritamente aditivo: nunca remove tabelas, procedures, triggers, views, índices ou grants órfãos. |

## Pré-requisitos e Build

- **Go 1.24+** (`CGO_ENABLED=0` suportado nativamente no Windows).
- Biblioteca cliente do Firebird 2.5 (`fbclient.dll`) disponível no `PATH`, em `C:\Program Files\Firebird\Firebird_2_5\bin\fbclient.dll` (descoberta automática), ou informada explicitamente via `ConnectOptions.ClientLibraryPath` / `-fbclient`.

```powershell
$env:CGO_ENABLED="0"
go build -o build/godbcompare.exe ./cmd/godbcompare
```

## Uso como Biblioteca Go

```go
package main

import (
	"context"
	"fmt"

	"godbcompare/pkg/apply"
	"godbcompare/pkg/godbcompare"
)

func main() {
	ctx := context.Background()

	master := godbcompare.ConnectOptions{
		Database: "C:/Atualiza/DADOS.GDB",
		User:     "SYSDBA",
		Password: "masterkey",
		Charset:  "WIN1252",
	}
	target := godbcompare.ConnectOptions{
		Host:     "127.0.0.1",
		Port:     3050,
		Database: "C:/Dados/CLIENTE.GDB",
		User:     "SYSDBA",
		Password: "masterkey",
		Charset:  "WIN1252",
	}
	opts := godbcompare.CompareOptions{
		DropPolicy:         godbcompare.DropPolicyMirrorSafe,
		LockTimeoutSeconds: 15,
		OnProgress: func(ev apply.ProgressEvent) {
			fmt.Printf("[%d/%d] %s %s (err=%v)\n", ev.Index, ev.Total, ev.Change.Kind, ev.Change.Name, ev.Err)
		},
	}

	// 1. Apenas inspecionar plano e exportar script SQL compatível com isql:
	plan, err := godbcompare.Compare(ctx, master, target, opts)
	if err != nil {
		panic(err)
	}
	sqlScript, _ := godbcompare.FormatSQL(plan)
	fmt.Println(sqlScript)

	// 2. Ou sincronizar diretamente o banco target:
	result, err := godbcompare.Sync(ctx, master, target, opts)
	if err != nil {
		panic(err)
	}
	fmt.Println(result.Summary())
}
```

## Uso do CLI de Referência

```powershell
# Pré-visualizar mudanças (dry-run) e exportar script SQL auditável:
.\build\godbcompare.exe -master="C:/Atualiza/DADOS.GDB" `
                        -target="C:/Dados/ALVO.GDB" `
                        -drop-policy=safe `
                        -output-sql="migracao.sql" `
                        -dry-run

# Aplicar sincronização:
.\build\godbcompare.exe -master="C:/Atualiza/DADOS.GDB" `
                        -target="C:/Dados/ALVO.GDB"
```

### Flags do CLI

| Flag | Descrição |
|---|---|
| `-master`, `-target` | String de conexão Firebird (`caminho` local ou `host/porta:caminho`) |
| `-master-user`, `-target-user` | Usuário (padrão `SYSDBA`) |
| `-master-password`, `-target-password` | Senha (padrão `masterkey`) |
| `-master-role`, `-target-role` | SQL role (opcional) |
| `-charset` | Charset de conexão (padrão `WIN1252`) |
| `-fbclient` | Caminho explícito opcional para `fbclient.dll` |
| `-drop-policy` | `mirror` *(padrão)* \| `safe` \| `additive` |
| `-output-sql` | Salva o plano como script `.sql` compatível com `isql.exe` (`SET TERM`) |
| `-lock-timeout` | Timeout em segundos para locks de DDL no target (padrão `10`) |
| `-dry-run` | Apenas calcula e exibe o plano sem alterar o banco target |
| `-skip-row-count-check` | Desativa a conferência `SELECT COUNT(*)` antes/depois em todas as tabelas |
| `-log-level`, `-log-format` | Nível (`debug`\|`info`\|`warn`\|`error`) e formato (`text`\|`json`) |

## Limitações Estruturais do Motor Firebird 2.5

- **Aumento apenas de escala decimal** (ex: `NUMERIC(15,3) -> NUMERIC(15,5)`): o próprio motor Firebird 2.5 rejeita `ALTER COLUMN TYPE` quando a nova escala excede a atual (`"New scale specified for column must be at most ..."`), exigindo migração manual de dados via coluna auxiliar. Essas colunas permanecem sinalizadas com segurança em `Warnings`.
- **Conversão entre categorias incompatíveis** (ex: `VARCHAR -> INTEGER` ou `DECIMAL -> FLOAT`): rejeitada pelo `ALTER COLUMN TYPE` ou bloqueada por risco de truncamento/perda de precisão, reportada em `Warnings`.
- **Generators existentes**: apenas generators ausentes são criados; o valor atual (`GEN_ID`) de generators já existentes no target nunca é sobrescrito.
