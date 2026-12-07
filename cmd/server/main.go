// Команда server запускает QR Evacuation System.
//
//	server                     — запуск HTTP-сервера (по умолчанию)
//	server migrate             — только применить миграции
//	server create-admin <имя>  — создать администратора (пароль: ADMIN_PASSWORD или stdin)
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"qrevac/internal/api"
	"qrevac/internal/auth"
	"qrevac/internal/config"
	"qrevac/internal/database"
	"qrevac/internal/repositories"
	"qrevac/internal/sensors"
	"qrevac/internal/services"
	"qrevac/internal/simulation"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log, os.Args[1:]); err != nil {
		log.Error("завершение с ошибкой", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger, args []string) error {
	cmd := "serve"
	if len(args) > 0 {
		cmd = args[0]
	}
	if cmd != "serve" && cmd != "migrate" && cmd != "create-admin" {
		return fmt.Errorf("неизвестная команда %q (доступны: serve, migrate, create-admin)", cmd)
	}

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := database.Connect(ctx, cfg.DatabaseURL, log)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := database.Migrate(ctx, pool, log); err != nil {
		return err
	}
	store := auth.NewStore(pool, cfg.SessionTTL)

	switch cmd {
	case "migrate":
		return nil
	case "create-admin":
		return createAdmin(ctx, log, store, args[1:])
	}

	if err := os.MkdirAll(cfg.DataDir, 0o750); err != nil {
		return fmt.Errorf("каталог данных: %w", err)
	}
	if err := bootstrapAdmin(ctx, log, store, cfg); err != nil {
		return err
	}

	go func() {
		t := time.NewTicker(time.Hour)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if n, err := store.PurgeExpired(ctx); err != nil {
					log.Warn("очистка сессий", "err", err)
				} else if n > 0 {
					log.Info("удалены истёкшие сессии", "count", n)
				}
			}
		}
	}()

	repo := repositories.New(pool)
	if n, err := repo.AbortActiveSessions(ctx); err != nil {
		return err
	} else if n > 0 {
		log.Warn("закрыты симуляции, прерванные перезапуском сервера", "count", n)
	}
	sensorSvc := sensors.NewService(repo)
	simMgr := simulation.NewManager(services.NewSimBackend(repo, sensorSvc, log), log)
	routeSvc := services.NewRouteService(repo, log, simMgr.ActiveSession)

	go watchdog(ctx, log, repo)

	srv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           api.New(cfg, repo, store, log, api.Deps{Sensors: sensorSvc, Routes: routeSvc, Sim: simMgr}).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	errc := make(chan error, 1)
	go func() {
		log.Info("сервер запущен", "addr", cfg.ListenAddr)
		errc <- srv.ListenAndServe()
	}()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		log.Info("получен сигнал остановки")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	}
}

func createAdmin(ctx context.Context, log *slog.Logger, store *auth.Store, args []string) error {
	if len(args) != 1 {
		return errors.New("использование: server create-admin <логин>")
	}
	password := os.Getenv("ADMIN_PASSWORD")
	if password == "" {
		fmt.Fprint(os.Stderr, "Пароль (не короче 10 символов): ")
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && line == "" {
			return fmt.Errorf("чтение пароля: %w", err)
		}
		password = strings.TrimRight(line, "\r\n")
	}
	id, err := store.CreateUser(ctx, args[0], password, "admin")
	if err != nil {
		return err
	}
	log.Info("администратор создан", "id", id, "username", args[0])
	return nil
}

// bootstrapAdmin создаёт первого администратора из ADMIN_USERNAME/ADMIN_PASSWORD,
// но только если в системе ещё нет ни одного пользователя.
func bootstrapAdmin(ctx context.Context, log *slog.Logger, store *auth.Store, cfg *config.Config) error {
	if cfg.AdminUsername == "" || cfg.AdminPassword == "" {
		return nil
	}
	n, err := store.CountUsers(ctx)
	if err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	if strings.HasPrefix(cfg.AdminPassword, "CHANGE_ME") {
		return errors.New("ADMIN_PASSWORD содержит значение-заглушку из .env.example: задайте свой пароль")
	}
	id, err := store.CreateUser(ctx, cfg.AdminUsername, cfg.AdminPassword, "admin")
	if err != nil {
		return fmt.Errorf("создание первоначального администратора: %w", err)
	}
	log.Info("создан первоначальный администратор; удалите ADMIN_PASSWORD из .env", "id", id, "username", cfg.AdminUsername)
	return nil
}

// watchdog помечает неисправными датчики реальных устройств, давно не приславшие показаний,
// и удаляет старые показания.
func watchdog(ctx context.Context, log *slog.Logger, repo *repositories.Repo) {
	check := time.NewTicker(15 * time.Second)
	prune := time.NewTicker(time.Hour)
	defer check.Stop()
	defer prune.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-check.C:
			if n, err := repo.MarkStaleSensors(ctx, 90*time.Second); err != nil {
				log.Warn("проверка связи с датчиками", "err", err)
			} else if n > 0 {
				log.Warn("датчики без связи переведены в неисправность", "count", n)
			}
		case <-prune.C:
			if n, err := repo.PruneReadings(ctx, 24*time.Hour); err != nil {
				log.Warn("очистка показаний", "err", err)
			} else if n > 0 {
				log.Info("удалены старые показания", "count", n)
			}
		}
	}
}
