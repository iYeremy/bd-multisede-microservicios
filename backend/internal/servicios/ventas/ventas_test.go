package ventas

import (
	"encoding/json"
	"testing"
)

// prueba de tabla: una lista de casos y un solo for que los revisa todos.
// es la forma mas comun de escribir pruebas en go.
func TestValidarPedido(t *testing.T) {
	casos := []struct {
		nombre string
		json   string
		valido bool
	}{
		{"bien", `{"id_cliente":5,"productos":[{"id_producto":1,"cantidad":3}]}`, true},
		{"sin cliente", `{"productos":[{"id_producto":1,"cantidad":3}]}`, false},
		{"sin productos", `{"id_cliente":5,"productos":[]}`, false},
		{"cantidad cero", `{"id_cliente":5,"productos":[{"id_producto":1,"cantidad":0}]}`, false},
		{"cantidad negativa", `{"id_cliente":5,"productos":[{"id_producto":1,"cantidad":-2}]}`, false},
		{"repetido", `{"id_cliente":5,"productos":[{"id_producto":1,"cantidad":1},{"id_producto":1,"cantidad":2}]}`, false},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			var sp solicitudPedido
			if err := json.Unmarshal([]byte(c.json), &sp); err != nil {
				t.Fatal(err)
			}
			err := sp.validar()
			if (err == nil) != c.valido {
				t.Errorf("valido = %v, se esperaba %v (error: %v)", err == nil, c.valido, err)
			}
		})
	}
}

func TestFragmentos(t *testing.T) {
	if got := NombreFragmento(3); got != "ventas.ped_cali" {
		t.Errorf("sede 3 = %q", got)
	}
	if _, err := fragmentoDe(9); err != ErrSedeInvalida {
		t.Errorf("sede 9 deberia ser invalida, dio %v", err)
	}
	// el nombre se escapa con comillas: asi nunca se puede inyectar sql
	f, _ := fragmentoDe(1)
	if got := f.detalle.Sanitize(); got != `"ventas"."det_ped_bogota"` {
		t.Errorf("Sanitize = %s", got)
	}
}

// TestTransiciones revisa la maquina de estados: cada flecha valida y,
// sobre todo, que no se pueda devolver un pedido ni revivir uno terminal.
func TestTransiciones(t *testing.T) {
	casos := []struct {
		actual, nueva string
		valida        bool
	}{
		{"PENDIENTE", "CONFIRMADO", true},
		{"PENDIENTE", "ANULADO", true},
		{"PENDIENTE", "ENTREGADO", false},
		{"CONFIRMADO", "ENTREGADO", true},
		{"CONFIRMADO", "ANULADO", true},
		{"CONFIRMADO", "PENDIENTE", false},
		{"ENTREGADO", "PENDIENTE", false},
		{"ENTREGADO", "ANULADO", false},
		{"ANULADO", "CONFIRMADO", false},
		{"ANULADO", "PENDIENTE", false},
		{"PENDIENTE", "PENDIENTE", true}, // repetir es idempotente
		{"ANULADO", "ANULADO", true},
	}
	for _, c := range casos {
		if got := TransicionValida(c.actual, c.nueva); got != c.valida {
			t.Errorf("%s -> %s = %v, se esperaba %v", c.actual, c.nueva, got, c.valida)
		}
	}

	if got := EstadosSiguientes("PENDIENTE"); len(got) != 2 || got[0] != "CONFIRMADO" || got[1] != "ANULADO" {
		t.Errorf("siguientes de PENDIENTE = %v", got)
	}
	if got := EstadosSiguientes("ENTREGADO"); len(got) != 0 {
		t.Errorf("siguientes de ENTREGADO = %v", got)
	}
	for _, estado := range []string{"PENDIENTE", "CONFIRMADO", "ENTREGADO", "ANULADO"} {
		if !EstadoValido(estado) {
			t.Errorf("%s deberia ser un estado valido", estado)
		}
	}
	for _, estado := range []string{"", "VOLANDO", "pendiente"} {
		if EstadoValido(estado) {
			t.Errorf("%q no deberia ser un estado valido", estado)
		}
	}
	// EstadosSiguientes devuelve una copia: tocar el resultado no cambia la tabla
	siguientes := EstadosSiguientes("PENDIENTE")
	siguientes[0] = "HACKEADO"
	if got := EstadosSiguientes("PENDIENTE")[0]; got != "CONFIRMADO" {
		t.Errorf("EstadosSiguientes expone la tabla interna: %v", got)
	}
}

func TestMediosPago(t *testing.T) {
	for _, medio := range []string{"EFECTIVO", "TARJETA_DEBITO", "TARJETA_CREDITO", "TRANSFERENCIA"} {
		if !mediosPago[medio] {
			t.Errorf("el medio %s deberia ser valido", medio)
		}
	}
	for _, medio := range []string{"", "BITCOIN", "efectivo"} {
		if mediosPago[medio] {
			t.Errorf("el medio %q no deberia ser valido", medio)
		}
	}
}
