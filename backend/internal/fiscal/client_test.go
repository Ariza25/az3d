package fiscal

import (
	"context"
	"testing"
	"time"
)

func TestUFToCUFAndCleanDigits(t *testing.T) {
	code, ok := UFToCUF("sp")
	if !ok || code != 35 {
		t.Fatalf("esperava SP=35, obteve %d (%v)", code, ok)
	}
	if _, ok := UFToCUF("XX"); ok {
		t.Fatalf("UF inexistente nao deveria ser valida")
	}
	if got := CleanDigits("12.345.678/0001-99"); got != "12345678000199" {
		t.Fatalf("CleanDigits inesperado: %s", got)
	}
}

func TestHealthHandlesMissingBinaryGracefully(t *testing.T) {
	client := NewCLIClient("php-bin-inexistente-az3d-test", "./fiscal/cli.php", 2*time.Second)
	res, err := client.Health(context.Background())
	if err != nil {
		t.Fatalf("Health nao deveria retornar erro fatal: %v", err)
	}
	if res.OK {
		t.Fatalf("Health deveria retornar ok=false quando binario nao existe")
	}
	if res.Error == "" {
		t.Fatalf("Health deveria explicar erro quando binario nao existe")
	}
}
