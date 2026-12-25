package main

import (
	"context"
	"errors"
	"os/exec"
)

// Return only fixed messages. Manager stderr can contain private paths or credentials.
func connectionFailure(ctx context.Context, err error) string {
	if ctx.Err() != nil {
		return "Истекло время применения настроек. Проверьте журнал naiveproxy-manager-bridge."
	}
	var e *exec.ExitError
	if errors.As(err, &e) {
		switch e.ExitCode() {
		case 60:
			return "Не удалось начать изменение. Проверьте блокировку и незавершённые транзакции."
		case 61:
			return "Не удалось прочитать параметры подключения или список пользователей."
		case 62:
			return "Проверка целостности файлов подключения не прошла. Проверьте манифест в диагностике."
		case 63:
			return "Не удалось сформировать конфигурацию Caddy. Проверьте версию сервера и параметры подключения."
		case 64:
			return "Не удалось сохранить настройки или создать резервную копию."
		case 65:
			return "Не удалось применить конфигурацию Caddy. Проверьте журнал naiveproxy-caddy."
		case 66:
			return "Проверка подключения после перезапуска Caddy не прошла. Проверьте TLS, порты и HTTPS через прокси."
		case 67:
			return "Не удалось обновить клиентские профили и QR-коды."
		case 68:
			return "Не удалось обновить манифест клиентских файлов."
		case 69:
			return "Не удалось применить правила UFW для порта подключения."
		case 70:
			return "Порт занят. Выберите свободный TCP-порт и при HTTP/3 проверьте UDP."
		}
	}
	return "Не удалось применить настройки. Подробности в журнале naiveproxy-manager-bridge."
}
