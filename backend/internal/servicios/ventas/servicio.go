// Package ventas es el microservicio de ventas: pedidos por sede (tablas
// ped_* y det_ped_*, una por sede), pagos y devoluciones. lee y escribe
// SOLO su base (andina_ventas) con svc_ventas.
package ventas

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// fragmento es el par de tablas de una sede: encabezado y detalle.
type fragmento struct {
	pedidos, detalle pgx.Identifier
}

var fragmentos = map[int]fragmento{
	1: {pgx.Identifier{"ventas", "ped_bogota"}, pgx.Identifier{"ventas", "det_ped_bogota"}},
	2: {pgx.Identifier{"ventas", "ped_medellin"}, pgx.Identifier{"ventas", "det_ped_medellin"}},
	3: {pgx.Identifier{"ventas", "ped_cali"}, pgx.Identifier{"ventas", "det_ped_cali"}},
	4: {pgx.Identifier{"ventas", "ped_cedi"}, pgx.Identifier{"ventas", "det_ped_cedi"}},
}

var (
	// ErrSedeInvalida: la sede no tiene fragmento.
	ErrSedeInvalida = errors.New("sede invalida")
	// ErrNoExiste: el pedido no existe en el fragmento de la sede.
	ErrNoExiste = errors.New("no existe")
	// ErrTransicion: el cambio de estado no sigue la maquina de estados.
	ErrTransicion = errors.New("transicion de estado invalida")
	// ErrPedidoAnulado: un pedido anulado ya no recibe pagos.
	ErrPedidoAnulado = errors.New("el pedido esta anulado")
	// ErrSaldoExcedido: los pagos confirmados no pueden superar el total.
	ErrSaldoExcedido = errors.New("el pago supera el saldo pendiente")
)

// transiciones es la maquina de estados de un pedido (RN-29 y dominio de
// estados): PENDIENTE -> CONFIRMADO -> ENTREGADO, o ANULADO desde los dos
// primeros. un estado no se puede devolver.
var transiciones = map[string][]string{
	"PENDIENTE":  {"CONFIRMADO", "ANULADO"},
	"CONFIRMADO": {"ENTREGADO", "ANULADO"},
	"ENTREGADO":  {},
	"ANULADO":    {},
}

// TransicionValida dice si un pedido puede pasar de "actual" a "nueva".
// repetir el mismo estado es un no-op valido (idempotencia).
func TransicionValida(actual, nueva string) bool {
	if actual == nueva {
		return true
	}
	for _, estado := range transiciones[actual] {
		if estado == nueva {
			return true
		}
	}
	return false
}

// EstadosSiguientes lista a que estados puede pasar un pedido.
func EstadosSiguientes(actual string) []string {
	return append([]string{}, transiciones[actual]...)
}

// EstadoValido dice si el nombre del estado existe en la maquina.
func EstadoValido(estado string) bool {
	_, ok := transiciones[estado]
	return ok
}

func fragmentoDe(sede int) (fragmento, error) {
	f, ok := fragmentos[sede]
	if !ok {
		return fragmento{}, ErrSedeInvalida
	}
	return f, nil
}

// NombreFragmento devuelve "ventas.ped_cali", para mostrarlo.
func NombreFragmento(sede int) string {
	f, ok := fragmentos[sede]
	if !ok {
		return ""
	}
	return f.pedidos[0] + "." + f.pedidos[1]
}

// Servicio guarda la conexion a la base de ventas.
type Servicio struct {
	db *pgxpool.Pool
}

// Pedido es el encabezado de un pedido.
type Pedido struct {
	IDSede        int       `json:"id_sede"`
	IDPedido      int       `json:"id_pedido"`
	IDAlmacen     int       `json:"id_almacen"`
	IDCliente     int       `json:"id_cliente"`
	Cliente       string    `json:"cliente,omitempty"` // lo pone catalogo
	IDEmpleado    int       `json:"id_empleado"`
	FechaPedido   time.Time `json:"fecha_pedido"`
	Estado        string    `json:"estado"`
	TotalCentavos int64     `json:"total_centavos"`
}

const columnasPedido = `id_sede, id_pedido, id_almacen, id_cliente, id_empleado, fecha_pedido, estado,
	(total_registrado * 100)::bigint`

func escanearPedido(row pgx.CollectableRow) (Pedido, error) {
	var p Pedido
	err := row.Scan(&p.IDSede, &p.IDPedido, &p.IDAlmacen, &p.IDCliente, &p.IDEmpleado, &p.FechaPedido, &p.Estado, &p.TotalCentavos)
	return p, err
}

// Pedidos devuelve los ultimos pedidos del fragmento de una sede.
func (s *Servicio) Pedidos(ctx context.Context, sede int, estado string, limite int) ([]Pedido, error) {
	f, err := fragmentoDe(sede)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT `+columnasPedido+`
		FROM `+f.pedidos.Sanitize()+`
		WHERE $1 = '' OR estado = $1
		ORDER BY fecha_pedido DESC, id_pedido DESC
		LIMIT $2`, estado, limite)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, escanearPedido)
}

// Linea es un producto de un pedido. precio_unitario es el precio del
// momento de la venta (precio historico): si despues cambia el precio de
// lista, el pedido no cambia.
type Linea struct {
	IDProducto             int    `json:"id_producto"`
	Producto               string `json:"producto,omitempty"` // lo pone catalogo
	Cantidad               int    `json:"cantidad"`
	PrecioUnitarioCentavos int64  `json:"precio_unitario_centavos"`
	SubtotalCentavos       int64  `json:"subtotal_centavos"`
}

// Detalle devuelve un pedido de la sede con sus lineas.
func (s *Servicio) Detalle(ctx context.Context, sede, id int) (Pedido, []Linea, error) {
	f, err := fragmentoDe(sede)
	if err != nil {
		return Pedido{}, nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+columnasPedido+` FROM `+f.pedidos.Sanitize()+` WHERE id_pedido = $1`, id)
	if err != nil {
		return Pedido{}, nil, err
	}
	p, err := pgx.CollectExactlyOneRow(rows, escanearPedido)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, nil, ErrNoExiste
	}
	if err != nil {
		return p, nil, err
	}

	rows, err = s.db.Query(ctx, `
		SELECT id_producto, cantidad, (precio_unitario * 100)::bigint
		FROM `+f.detalle.Sanitize()+`
		WHERE id_pedido = $1
		ORDER BY id_producto`, id)
	if err != nil {
		return p, nil, err
	}
	lineas, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Linea, error) {
		var l Linea
		err := row.Scan(&l.IDProducto, &l.Cantidad, &l.PrecioUnitarioCentavos)
		l.SubtotalCentavos = int64(l.Cantidad) * l.PrecioUnitarioCentavos
		return l, err
	})
	return p, lineas, err
}

// NuevoPedido es lo que hace falta para guardar un pedido, ya validado.
type NuevoPedido struct {
	Sede, Almacen, Cliente, Empleado int
	Lineas                           []Linea // con el precio de catalogo ya puesto
}

// Crear guarda el encabezado y todas las lineas en UNA transaccion: o se
// guarda todo, o nada (no pueden quedar pedidos sin detalle).
func (s *Servicio) Crear(ctx context.Context, np NuevoPedido) (Pedido, error) {
	f, err := fragmentoDe(np.Sede)
	if err != nil {
		return Pedido{}, err
	}
	var total int64
	for _, l := range np.Lineas {
		total += int64(l.Cantidad) * l.PrecioUnitarioCentavos
	}

	var p Pedido
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// id_pedido lo genera la tabla (GENERATED ALWAYS AS IDENTITY), y cada
		// fragmento lleva su propia cuenta. RETURNING lo devuelve sin otra consulta
		// los centavos se pasan a pesos dentro de sql: $5::numeric / 100 es exacto
		err := tx.QueryRow(ctx, `
			INSERT INTO `+f.pedidos.Sanitize()+`
			       (id_sede, id_almacen, id_cliente, id_empleado, fecha_pedido, total_registrado)
			VALUES ($1, $2, $3, $4, CURRENT_DATE, $5::numeric / 100)
			RETURNING `+columnasPedido,
			np.Sede, np.Almacen, np.Cliente, np.Empleado, total).
			Scan(&p.IDSede, &p.IDPedido, &p.IDAlmacen, &p.IDCliente, &p.IDEmpleado, &p.FechaPedido, &p.Estado, &p.TotalCentavos)
		if err != nil {
			return err
		}
		// las lineas van en un Batch: pgx manda todos los INSERT en UN solo
		// viaje a la base, en vez de uno por linea. con la base lejos (neon)
		// cada viaje cuesta ~150 ms, asi que esto importa
		lote := &pgx.Batch{}
		for _, l := range np.Lineas {
			lote.Queue(`
				INSERT INTO `+f.detalle.Sanitize()+` (id_sede, id_pedido, id_producto, cantidad, precio_unitario)
				VALUES ($1, $2, $3, $4, $5::numeric / 100)`,
				np.Sede, p.IDPedido, l.IDProducto, l.Cantidad, l.PrecioUnitarioCentavos)
		}
		// Close lee todas las respuestas y devuelve el primer error
		return tx.SendBatch(ctx, lote).Close() // error: ROLLBACK; nil: COMMIT
	})
	return p, err
}

// CambiarEstado aplica la maquina de estados a un pedido de la sede.
func (s *Servicio) CambiarEstado(ctx context.Context, sede, id int, nuevo string) (Pedido, error) {
	f, err := fragmentoDe(sede)
	if err != nil {
		return Pedido{}, err
	}

	var p Pedido
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var actual string
		err := tx.QueryRow(ctx, `
			SELECT estado FROM `+f.pedidos.Sanitize()+`
			WHERE id_pedido = $1
			FOR UPDATE`, id).Scan(&actual)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoExiste
		}
		if err != nil {
			return err
		}
		if !TransicionValida(actual, nuevo) {
			return fmt.Errorf("%w: de %s a %s", ErrTransicion, actual, nuevo)
		}
		return tx.QueryRow(ctx, `
			UPDATE `+f.pedidos.Sanitize()+`
			SET estado = $2
			WHERE id_pedido = $1
			RETURNING `+columnasPedido, id, nuevo).
			Scan(&p.IDSede, &p.IDPedido, &p.IDAlmacen, &p.IDCliente, &p.IDEmpleado,
				&p.FechaPedido, &p.Estado, &p.TotalCentavos)
	})
	return p, err
}

// Pago es una fila de ventas.pagos.
type Pago struct {
	IDPago        int       `json:"id_pago"`
	IDSede        int       `json:"id_sede"`
	IDPedido      int       `json:"id_pedido"`
	FechaPago     time.Time `json:"fecha_pago"`
	ValorCentavos int64     `json:"valor_centavos"`
	MedioPago     string    `json:"medio_pago"`
	Estado        string    `json:"estado"`
}

// NuevoPago es un pago ya validado por el handler.
type NuevoPago struct {
	Sede          int
	Pedido        int
	ValorCentavos int64
	MedioPago     string
	Estado        string
	Fecha         *time.Time
}

// RegistrarPago guarda un pago del pedido y devuelve el saldo que queda.
// bloquea el pedido para que dos pagos simultaneos no se salten el saldo.
func (s *Servicio) RegistrarPago(ctx context.Context, np NuevoPago) (Pago, int64, error) {
	f, err := fragmentoDe(np.Sede)
	if err != nil {
		return Pago{}, 0, err
	}

	var p Pago
	var saldo int64
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var estado string
		var total int64
		err := tx.QueryRow(ctx, `
			SELECT estado, (total_registrado * 100)::bigint
			FROM `+f.pedidos.Sanitize()+`
			WHERE id_pedido = $1
			FOR UPDATE`, np.Pedido).Scan(&estado, &total)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoExiste
		}
		if err != nil {
			return err
		}
		if estado == "ANULADO" {
			return ErrPedidoAnulado
		}

		if np.Estado == "CONFIRMADO" {
			var pagado int64
			err := tx.QueryRow(ctx, `
				SELECT (COALESCE(sum(valor), 0) * 100)::bigint
				FROM ventas.pagos
				WHERE id_sede = $1 AND id_pedido = $2 AND estado = 'CONFIRMADO'`,
				np.Sede, np.Pedido).Scan(&pagado)
			if err != nil {
				return err
			}
			if pagado+np.ValorCentavos > total {
				return fmt.Errorf("%w: total %d centavos, pagado %d, intento %d",
					ErrSaldoExcedido, total, pagado, np.ValorCentavos)
			}
		}

		err = tx.QueryRow(ctx, `
			INSERT INTO ventas.pagos (id_sede, id_pedido, fecha_pago, valor, medio_pago, estado)
			VALUES ($1, $2, COALESCE($3::date, CURRENT_DATE), $4::numeric / 100, $5, $6)
			RETURNING id_pago, fecha_pago`,
			np.Sede, np.Pedido, np.Fecha, np.ValorCentavos, np.MedioPago, np.Estado).
			Scan(&p.IDPago, &p.FechaPago)
		if err != nil {
			return err
		}
		p.IDSede, p.IDPedido = np.Sede, np.Pedido
		p.ValorCentavos, p.MedioPago, p.Estado = np.ValorCentavos, np.MedioPago, np.Estado

		var pagado int64
		err = tx.QueryRow(ctx, `
			SELECT (COALESCE(sum(valor), 0) * 100)::bigint
			FROM ventas.pagos
			WHERE id_sede = $1 AND id_pedido = $2 AND estado = 'CONFIRMADO'`,
			np.Sede, np.Pedido).Scan(&pagado)
		if err != nil {
			return err
		}
		saldo = max(total-pagado, 0)
		return nil
	})
	return p, saldo, err
}

// PagosDe devuelve los pagos de un pedido y su saldo confirmado.
func (s *Servicio) PagosDe(ctx context.Context, sede, id int) ([]Pago, int64, error) {
	f, err := fragmentoDe(sede)
	if err != nil {
		return nil, 0, err
	}
	var total int64
	err = s.db.QueryRow(ctx, `
		SELECT (total_registrado * 100)::bigint
		FROM `+f.pedidos.Sanitize()+`
		WHERE id_pedido = $1`, id).Scan(&total)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, ErrNoExiste
	}
	if err != nil {
		return nil, 0, err
	}

	rows, err := s.db.Query(ctx, `
		SELECT id_pago, id_sede, id_pedido, fecha_pago, (valor * 100)::bigint, medio_pago, estado
		FROM ventas.pagos
		WHERE id_sede = $1 AND id_pedido = $2
		ORDER BY fecha_pago, id_pago`, sede, id)
	if err != nil {
		return nil, 0, err
	}
	pagos, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Pago, error) {
		var p Pago
		err := row.Scan(&p.IDPago, &p.IDSede, &p.IDPedido, &p.FechaPago, &p.ValorCentavos,
			&p.MedioPago, &p.Estado)
		return p, err
	})
	if err != nil {
		return nil, 0, err
	}

	var pagado int64
	for _, p := range pagos {
		if p.Estado == "CONFIRMADO" {
			pagado += p.ValorCentavos
		}
	}
	return pagos, max(total-pagado, 0), nil
}
