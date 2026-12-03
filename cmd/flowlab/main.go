package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"flowlab/internal/api"
	"flowlab/internal/scheduler"
	"flowlab/internal/storage"
)

func main() {
	port := flag.Int("port", 8077, "Porta TCP local")
	path := flag.String("data", "flowlab.db", "Banco SQLite")
	frontend := flag.String("frontend", "frontend/dist", "Diretório do frontend compilado")
	backup := flag.String("backup", "", "Cria uma cópia consistente em um arquivo novo e sai")
	limits := scheduler.DefaultLimits()
	flag.IntVar(&limits.Retention, "retention", limits.Retention, "Execuções concluídas a preservar (1–100)")
	flag.IntVar(&limits.Workers, "workers", limits.Workers, "Execuções simultâneas (1–2)")
	flag.IntVar(&limits.Parallel, "parallel", limits.Parallel, "Blocos ativos por execução (1–4)")
	flag.IntVar(&limits.Capacity, "queue", limits.Capacity, "Vagas na fila (1–20)")
	flag.IntVar(&limits.Seconds, "timeout", limits.Seconds, "Timeout por execução, em segundos (1–60)")
	flag.Parse()
	if *port < 1 || *port > 65535 {
		log.Fatal("Porta inválida")
	}
	file, err := os.OpenFile(*path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		log.Fatal(err)
	}
	defer file.Close()
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		log.Fatal("Banco em uso por outro processo FlowLab")
	}
	store, err := storage.Open(*path)
	if err != nil {
		log.Fatal(err)
	}
	defer store.Close()
	if *backup != "" {
		directory := filepath.Dir(*backup)
		stage, err := os.MkdirTemp(directory, ".flowlab-backup-")
		if err != nil {
			log.Fatal(err)
		}
		temp := filepath.Join(stage, "backup.db")
		err = func() error {
			defer os.Remove(stage)
			defer os.Remove(temp)
			if _, err := store.Exec("VACUUM INTO ?", temp); err != nil {
				return err
			}
			if err := os.Chmod(temp, 0600); err != nil {
				return err
			}
			return os.Link(temp, *backup)
		}()
		if err != nil {
			log.Fatal(err)
		}
		return
	}
	queue := scheduler.New(store, limits)
	defer queue.Close()
	addr := fmt.Sprintf("127.0.0.1:%d", *port)
	server := &http.Server{Addr: addr, Handler: api.New(store, queue, addr, http.FileServer(http.Dir(*frontend))),
		ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 8 * time.Second, WriteTimeout: 12 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16384}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	exited := make(chan error, 1)
	go func() { exited <- server.ListenAndServe() }()
	log.Printf("FlowLab em http://%s", addr)
	select {
	case err := <-exited:
		if !errors.Is(err, http.ErrServerClosed) {
			log.Print(err)
			os.Exit(1)
		}
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		if server.Shutdown(shutdown) != nil {
			_ = server.Close()
		}
	}
}
