package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"sort"
	"strings"
)

// runBkoOperador is the `web_app bko-operador` subcommand: it creates the
// account if needed, grants the back-office permission and prints a one-time
// password link (docs/specs/bko_acesso.md §3.5, K6). It opens the same
// database as the server (BACEN_RAW_DB) and works while the server runs.
func runBkoOperador(ctx context.Context, cfg config, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("bko-operador", flag.ContinueOnError)
	fs.SetOutput(out)
	email := fs.String("email", "", "e-mail of the operator's account")
	name := fs.String("name", "", "name (only for a new account)")
	raiz := fs.String("raiz", "", "company CNPJ raiz (only for a new account)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*email) == "" {
		fs.Usage()
		return errors.New("--email is required")
	}
	a, err := build(ctx, cfg)
	if err != nil {
		return err
	}
	defer a.Close()
	link, created, errs, err := a.appSvc.EnsureOperator(ctx, *email, *name, *raiz)
	if err != nil {
		return err
	}
	if len(errs) > 0 {
		keys := make([]string, 0, len(errs))
		for k := range errs {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var msgs []string
		for _, k := range keys {
			msgs = append(msgs, k+": "+errs[k])
		}
		return errors.New(strings.Join(msgs, "; "))
	}
	what := "Acesso ao back-office liberado para a conta existente"
	if created {
		what = "Conta criada com acesso ao back-office"
	}
	fmt.Fprintf(out, "%s: %s\n", what, strings.ToLower(strings.TrimSpace(*email)))
	if link != "" {
		fmt.Fprintf(out, "Link para definir a senha (vale 7 dias, uma vez):\n%s\n", link)
		if strings.HasPrefix(link, "/") {
			fmt.Fprintln(out, "(APP_BASE_URL não está definido: abra o link no endereço do servidor, ex.: http://localhost:8080"+link+")")
		}
	} else {
		fmt.Fprintln(out, "A conta já tem senha: entre em /app/entrar e abra /bko.")
	}
	return nil
}
