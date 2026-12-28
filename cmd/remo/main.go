// Command remo es el servicio local del gimnasio.
//
//	remo                              abre Remo en el navegador
//	remo importar socios.csv          trae socios y mensualidades de un CSV
//	remo importar -ensayo socios.csv  revisa el CSV sin guardar nada
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/miguelacaceresrios/remo/internal/access"
	"github.com/miguelacaceresrios/remo/internal/auth"
	"github.com/miguelacaceresrios/remo/internal/httpapi"
	"github.com/miguelacaceresrios/remo/internal/importer"
	"github.com/miguelacaceresrios/remo/internal/store"
	"github.com/miguelacaceresrios/remo/internal/turnstile"
	"github.com/miguelacaceresrios/remo/web"
)

const backupsToKeep = 30

func main() {
	log.SetFlags(log.Ldate | log.Ltime)
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "remo:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	flags := flag.NewFlagSet("remo", flag.ContinueOnError)
	data := flags.String("datos", ".", "carpeta de la base, las fotos y las copias")
	port := flags.Int("puerto", 8787, "puerto en este equipo")
	noBrowser := flags.Bool("sin-navegador", false, "no abrir la ventana al arrancar")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if err := os.MkdirAll(*data, 0o700); err != nil {
		return err
	}
	switch flags.Arg(0) {
	case "":
		return serve(*data, *port, !*noBrowser)
	case "importar":
		return importCSV(*data, flags.Args()[1:])
	default:
		return fmt.Errorf("no conozco la orden %q; existe: importar", flags.Arg(0))
	}
}

func serve(data string, port int, openBrowser bool) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Primero el puerto: si Remo ya está abierto, esta copia no toca la base.
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("no se pudo usar %s; ¿Remo ya está abierto? (%w)", addr, err)
	}
	defer listener.Close()

	db, err := store.Open(filepath.Join(data, "remo.db"))
	if err != nil {
		return err
	}
	defer db.Close()

	backup := func() {
		path, err := store.Backup(ctx, db, filepath.Join(data, "copias"), time.Now(), backupsToKeep)
		if err != nil {
			log.Printf("NO SE PUDO HACER LA COPIA DE SEGURIDAD: %v", err)
			return
		}
		log.Printf("copia del día: %s", path)
	}
	backup()
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Hour): // la copia del día se hace una sola vez
				backup()
			}
		}
	}()

	api := &httpapi.Server{
		DB:     db,
		Auth:   auth.New(db, time.Now, bcrypt.DefaultCost),
		Gate:   access.NewGate(db, turnstile.Simulated{}, time.Now),
		Now:    time.Now,
		Photos: filepath.Join(data, "fotos"),
		Web:    web.Files,
	}
	server := &http.Server{
		Handler:           api.Routes(),
		ReadHeaderTimeout: 5 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx }, // al cerrar, corta los flujos en vivo
	}
	go func() {
		<-ctx.Done()
		grace, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(grace)
	}()

	url := "http://" + addr
	log.Printf("Remo está en %s (Ctrl+C para cerrar)", url)
	if openBrowser {
		open(url)
	}
	if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func open(url string) {
	name, args := "xdg-open", []string{url}
	switch runtime.GOOS {
	case "windows":
		name, args = "rundll32", []string{"url.dll,FileProtocolHandler", url}
	case "darwin":
		name = "open"
	}
	if err := exec.Command(name, args...).Start(); err != nil {
		log.Printf("abre %s en el navegador", url)
	}
}

func importCSV(data string, args []string) error {
	flags := flag.NewFlagSet("importar", flag.ContinueOnError)
	dryRun := flags.Bool("ensayo", false, "revisar sin guardar")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 1 {
		return errors.New("uso: remo importar [-ensayo] archivo.csv")
	}
	file, err := os.Open(flags.Arg(0))
	if err != nil {
		return err
	}
	defer file.Close()

	db, err := store.Open(filepath.Join(data, "remo.db"))
	if err != nil {
		return err
	}
	defer db.Close()

	result, err := importer.Import(context.Background(), db, time.Now(), file, *dryRun)
	if err != nil {
		return err
	}
	fmt.Printf("Filas: %d\nSocios nuevos: %d\nMensualidades nuevas: %d\nMensualidades que ya estaban: %d\n",
		result.Rows, result.NewMembers, result.NewMemberships, result.Repeated)
	for _, p := range result.Problems {
		fmt.Printf("Línea %d, no se importó: %s\n", p.Line, p.Reason)
	}
	if *dryRun {
		fmt.Println("Fue un ensayo: no se guardó nada.")
	}
	return nil
}
