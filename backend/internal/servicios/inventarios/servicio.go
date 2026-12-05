// Package inventarios es el microservicio de inventarios: existencias por
// sede (una tabla por sede: los fragmentos inv_*) y transferencias. lee y
// escribe SOLO su base (andina_inventarios) con svc_inventarios.
package inventarios

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// fragmentos: la sede decide la tabla. es la fragmentacion horizontal del
// diseno vista desde el backend: cada sede consulta solo su pedazo.
var fragmentos = map[int]pgx.Identifier{
	1: {"inventarios", "inv_bogota"},
	2: {"inventarios", "inv_medellin"},
	3: {"inventarios", "inv_cali"},
	4: {"inventarios", "inv_cedi"},
}

var (
	// ErrSedeInvalida: la sede no tiene fragmento.
	ErrSedeInvalida = errors.New("sede invalida")
	// ErrNoExiste: la transferencia no existe.
	ErrNoExiste = errors.New("no existe")
	// ErrEstadoInvalido: la transferencia no esta en el estado que pide la accion.
	ErrEstadoInvalido = errors.New("estado invalido")
	// ErrStockInsuficiente: el almacen de origen no tiene lo que se despacha.
	ErrStockInsuficiente = errors.New("stock insuficiente")
	// ErrProductoInvalido: un producto de la peticion no es parte del traslado.
	ErrProductoInvalido = errors.New("producto invalido")
)

// Fragmento devuelve el nombre de la tabla de una sede ("inventarios.inv_cali").
func Fragmento(sede int) (string, error) {
	f, ok := fragmentos[sede]
	if !ok {
		return "", ErrSedeInvalida
	}
	// Sanitize pone comillas: "inventarios"."inv_cali". el nombre solo puede
	// salir de este mapa, nunca de lo que mande el usuario
	return f.Sanitize(), nil
}

// Servicio guarda la conexion a la base de inventarios.
type Servicio struct {
	db *pgxpool.Pool
}

// Existencia es una fila de inventario.
type Existencia struct {
	IDAlmacen          int       `json:"id_almacen"`
	IDProducto         int       `json:"id_producto"`
	Producto           string    `json:"producto,omitempty"` // lo pone catalogo
	ExistenciaActual   int       `json:"existencia_actual"`
	StockMinimo        int       `json:"stock_minimo"`
	BajoMinimo         bool      `json:"bajo_minimo"`
	FechaActualizacion time.Time `json:"fecha_actualizacion"`
}

// Existencias lee el fragmento de una sede. soloBajos: solo lo que esta
// por debajo del stock minimo.
func (s *Servicio) Existencias(ctx context.Context, sede int, soloBajos bool) ([]Existencia, error) {
	tabla, err := Fragmento(sede)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT id_almacen, id_producto, existencia_actual, stock_minimo,
		       existencia_actual < stock_minimo, fecha_actualizacion
		FROM `+tabla+`
		WHERE NOT $1 OR existencia_actual < stock_minimo
		ORDER BY id_almacen, id_producto`, soloBajos)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Existencia, error) {
		var e Existencia
		err := row.Scan(&e.IDAlmacen, &e.IDProducto, &e.ExistenciaActual, &e.StockMinimo, &e.BajoMinimo, &e.FechaActualizacion)
		return e, err
	})
}

// Transferencia es un traslado entre almacenes, con el total de su detalle.
type Transferencia struct {
	ID               int        `json:"id_transferencia"`
	AlmacenOrigen    int        `json:"id_almacen_origen"`
	AlmacenDestino   int        `json:"id_almacen_destino"`
	NombreOrigen     string     `json:"almacen_origen,omitempty"`  // lo pone catalogo
	NombreDestino    string     `json:"almacen_destino,omitempty"` // lo pone catalogo
	FechaSolicitud   time.Time  `json:"fecha_solicitud"`
	FechaDespacho    *time.Time `json:"fecha_despacho"` // puntero: puede ser NULL
	FechaRecepcion   *time.Time `json:"fecha_recepcion"`
	Estado           string     `json:"estado"`
	Productos        int        `json:"productos"`
	UnidadesEnviadas int        `json:"unidades_enviadas"`
}

// DetalleTransferencia es una linea del traslado.
type DetalleTransferencia struct {
	IDProducto       int    `json:"id_producto"`
	Producto         string `json:"producto,omitempty"` // lo pone catalogo
	CantidadEnviada  int    `json:"cantidad_enviada"`
	CantidadRecibida *int   `json:"cantidad_recibida"` // NULL mientras esta en transito
}

const columnasTransferencia = `t.id_transferencia, t.id_almacen_origen, t.id_almacen_destino,
	t.fecha_solicitud, t.fecha_despacho, t.fecha_recepcion, t.estado,
	count(d.id_producto)::int, COALESCE(sum(d.cantidad_enviada), 0)::int`

func escanearTransferencia(row pgx.CollectableRow) (Transferencia, error) {
	var t Transferencia
	err := row.Scan(&t.ID, &t.AlmacenOrigen, &t.AlmacenDestino, &t.FechaSolicitud, &t.FechaDespacho,
		&t.FechaRecepcion, &t.Estado, &t.Productos, &t.UnidadesEnviadas)
	return t, err
}

// Transferencias devuelve las transferencias (opcional: de un estado).
func (s *Servicio) Transferencias(ctx context.Context, estado string) ([]Transferencia, error) {
	rows, err := s.db.Query(ctx, `
		SELECT `+columnasTransferencia+`
		FROM inventarios.transferencias t
		LEFT JOIN inventarios.detalle_transferencia d ON d.id_transferencia = t.id_transferencia
		WHERE $1 = '' OR t.estado = $1
		GROUP BY t.id_transferencia
		ORDER BY t.fecha_solicitud DESC, t.id_transferencia DESC`, estado)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, escanearTransferencia)
}

// Transferencia devuelve una transferencia con su detalle.
func (s *Servicio) Transferencia(ctx context.Context, id int) (Transferencia, []DetalleTransferencia, error) {
	rows, err := s.db.Query(ctx, `
		SELECT `+columnasTransferencia+`
		FROM inventarios.transferencias t
		LEFT JOIN inventarios.detalle_transferencia d ON d.id_transferencia = t.id_transferencia
		WHERE t.id_transferencia = $1
		GROUP BY t.id_transferencia`, id)
	if err != nil {
		return Transferencia{}, nil, err
	}
	t, err := pgx.CollectExactlyOneRow(rows, escanearTransferencia)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, nil, ErrNoExiste
	}
	if err != nil {
		return t, nil, err
	}

	rows, err = s.db.Query(ctx, `
		SELECT id_producto, cantidad_enviada, cantidad_recibida
		FROM inventarios.detalle_transferencia
		WHERE id_transferencia = $1
		ORDER BY id_producto`, id)
	if err != nil {
		return t, nil, err
	}
	lineas, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (DetalleTransferencia, error) {
		var l DetalleTransferencia
		err := row.Scan(&l.IDProducto, &l.CantidadEnviada, &l.CantidadRecibida)
		return l, err
	})
	return t, lineas, err
}

// Despachar marca la transferencia como DESPACHADA y descuenta del almacen
// de origen. todo va en una transaccion: si un producto no alcanza, no se
// descuenta ninguno ni cambia el estado.
func (s *Servicio) Despachar(ctx context.Context, id, sedeOrigen int) (Transferencia, error) {
	tabla, err := Fragmento(sedeOrigen)
	if err != nil {
		return Transferencia{}, err
	}

	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var origen int
		var estado string
		err := tx.QueryRow(ctx, `
			SELECT id_almacen_origen, estado
			FROM inventarios.transferencias
			WHERE id_transferencia = $1
			FOR UPDATE`, id).Scan(&origen, &estado)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoExiste
		}
		if err != nil {
			return err
		}
		if estado != "SOLICITADA" {
			return fmt.Errorf("%w: la transferencia esta %s", ErrEstadoInvalido, estado)
		}

		rows, err := tx.Query(ctx, `
			SELECT id_producto, cantidad_enviada
			FROM inventarios.detalle_transferencia
			WHERE id_transferencia = $1
			ORDER BY id_producto`, id)
		if err != nil {
			return err
		}
		lineas, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (DetalleTransferencia, error) {
			var l DetalleTransferencia
			err := row.Scan(&l.IDProducto, &l.CantidadEnviada)
			return l, err
		})
		if err != nil {
			return err
		}
		if len(lineas) == 0 {
			return fmt.Errorf("%w: la transferencia no tiene productos", ErrEstadoInvalido)
		}

		for _, l := range lineas {
			ct, err := tx.Exec(ctx, `
				UPDATE `+tabla+`
				SET existencia_actual = existencia_actual - $3,
				    fecha_actualizacion = now()
				WHERE id_almacen = $1 AND id_producto = $2 AND existencia_actual >= $3`,
				origen, l.IDProducto, l.CantidadEnviada)
			if err != nil {
				return err
			}
			if ct.RowsAffected() == 0 {
				return fmt.Errorf("%w: el producto %d en el almacen %d", ErrStockInsuficiente, l.IDProducto, origen)
			}
		}

		// GREATEST evita que una solicitud con fecha futura rompa el CHECK
		_, err = tx.Exec(ctx, `
			UPDATE inventarios.transferencias
			SET estado = 'DESPACHADA',
			    fecha_despacho = GREATEST(CURRENT_DATE, fecha_solicitud)
			WHERE id_transferencia = $1`, id)
		return err
	})
	if err != nil {
		return Transferencia{}, err
	}
	t, _, err := s.Transferencia(ctx, id)
	return t, err
}

// Recibir marca la transferencia como RECIBIDA, guarda lo recibido por
// producto y suma al almacen de destino. si cantidades es nil, se recibe
// todo lo enviado; si trae un producto, se usa esa cantidad (RN-23).
func (s *Servicio) Recibir(ctx context.Context, id, sedeDestino int, cantidades map[int]int) (Transferencia, error) {
	tabla, err := Fragmento(sedeDestino)
	if err != nil {
		return Transferencia{}, err
	}

	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var destino int
		var estado string
		err := tx.QueryRow(ctx, `
			SELECT id_almacen_destino, estado
			FROM inventarios.transferencias
			WHERE id_transferencia = $1
			FOR UPDATE`, id).Scan(&destino, &estado)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoExiste
		}
		if err != nil {
			return err
		}
		if estado != "DESPACHADA" {
			return fmt.Errorf("%w: la transferencia esta %s", ErrEstadoInvalido, estado)
		}

		rows, err := tx.Query(ctx, `
			SELECT id_producto, cantidad_enviada
			FROM inventarios.detalle_transferencia
			WHERE id_transferencia = $1
			ORDER BY id_producto`, id)
		if err != nil {
			return err
		}
		lineas, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (DetalleTransferencia, error) {
			var l DetalleTransferencia
			err := row.Scan(&l.IDProducto, &l.CantidadEnviada)
			return l, err
		})
		if err != nil {
			return err
		}

		// validar ANTES de escribir: todo producto recibido debe existir en
		// el detalle y no puede venir una cantidad negativa. RN-23 permite
		// que lo recibido difiera de lo enviado, asi que no se topa.
		enviadas := map[int]int{}
		for _, l := range lineas {
			enviadas[l.IDProducto] = l.CantidadEnviada
		}
		for producto, cantidad := range cantidades {
			if _, encontrado := enviadas[producto]; !encontrado {
				return fmt.Errorf("%w: el producto %d no esta en la transferencia", ErrProductoInvalido, producto)
			}
			if cantidad < 0 {
				return fmt.Errorf("%w: cantidad negativa para el producto %d", ErrProductoInvalido, producto)
			}
		}

		lote := &pgx.Batch{}
		for _, l := range lineas {
			recibida := l.CantidadEnviada
			if c, ok := cantidades[l.IDProducto]; ok {
				recibida = c
			}
			lote.Queue(`
				UPDATE inventarios.detalle_transferencia
				SET cantidad_recibida = $3
				WHERE id_transferencia = $1 AND id_producto = $2`, id, l.IDProducto, recibida)
			if recibida > 0 {
				lote.Queue(`
					INSERT INTO `+tabla+` AS inv
					       (id_sede, id_almacen, id_producto, existencia_actual, stock_minimo, fecha_actualizacion)
					VALUES ($1, $2, $3, $4, 0, now())
					ON CONFLICT (id_sede, id_almacen, id_producto)
					DO UPDATE SET existencia_actual = inv.existencia_actual + EXCLUDED.existencia_actual,
					              fecha_actualizacion = now()`,
					sedeDestino, destino, l.IDProducto, recibida)
			}
		}
		if err := tx.SendBatch(ctx, lote).Close(); err != nil {
			return err
		}

		_, err = tx.Exec(ctx, `
			UPDATE inventarios.transferencias
			SET estado = 'RECIBIDA',
			    fecha_recepcion = GREATEST(CURRENT_DATE, fecha_despacho)
			WHERE id_transferencia = $1`, id)
		return err
	})
	if err != nil {
		return Transferencia{}, err
	}
	t, _, err := s.Transferencia(ctx, id)
	return t, err
}

// LineaIngreso es un producto que entra al inventario.
type LineaIngreso struct {
	IDProducto int `json:"id_producto"`
	Cantidad   int `json:"cantidad"`
}

// Ingreso es una entrada de inventario pedida por otro servicio.
type Ingreso struct {
	Referencia string         `json:"referencia"` // clave de idempotencia
	Sede       int            `json:"id_sede"`
	Almacen    int            `json:"id_almacen"`
	Lineas     []LineaIngreso `json:"lineas"`
}

// AplicarIngreso suma cantidades al fragmento de una sede. si la referencia
// ya se aplico, no hace nada y devuelve false: asi un reintento no suma dos
// veces la misma recepcion.
func (s *Servicio) AplicarIngreso(ctx context.Context, ing Ingreso) (bool, error) {
	tabla, err := Fragmento(ing.Sede)
	if err != nil {
		return false, err
	}
	aplicada := false
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		ct, err := tx.Exec(ctx, `
			INSERT INTO inventarios.aplicaciones (referencia)
			VALUES ($1)
			ON CONFLICT (referencia) DO NOTHING`, ing.Referencia)
		if err != nil {
			return err
		}
		if ct.RowsAffected() == 0 {
			return nil // ya estaba aplicada
		}
		aplicada = true

		lote := &pgx.Batch{}
		for _, l := range ing.Lineas {
			lote.Queue(`
				INSERT INTO `+tabla+` AS inv
				       (id_sede, id_almacen, id_producto, existencia_actual, stock_minimo, fecha_actualizacion)
				VALUES ($1, $2, $3, $4, 0, now())
				ON CONFLICT (id_sede, id_almacen, id_producto)
				DO UPDATE SET existencia_actual = inv.existencia_actual + EXCLUDED.existencia_actual,
				              fecha_actualizacion = now()`,
				ing.Sede, ing.Almacen, l.IDProducto, l.Cantidad)
		}
		return tx.SendBatch(ctx, lote).Close()
	})
	return aplicada, err
}
