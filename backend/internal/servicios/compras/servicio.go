// Package compras es el microservicio de compras: ordenes de compra y sus
// recepciones. lee SOLO su base (andina_compras) con svc_compras.
package compras

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Servicio guarda la conexion a la base de compras.
type Servicio struct {
	db *pgxpool.Pool
}

var (
	// ErrNoExiste: la orden (o la recepcion) no existe.
	ErrNoExiste = errors.New("no existe")
	// ErrCancelada: una orden cancelada ya no recibe mercancia.
	ErrCancelada = errors.New("la orden esta cancelada")
	// ErrCompleta: una orden ya recibida no admite mas recepciones.
	ErrCompleta = errors.New("la orden ya esta recibida")
	// ErrProductoNoEnOrden: el producto no esta en el detalle de la orden.
	ErrProductoNoEnOrden = errors.New("ese producto no esta en la orden")
	// ErrCantidadInvalida: la cantidad no es positiva o supera lo pendiente.
	ErrCantidadInvalida = errors.New("cantidad no valida")
)

// Orden es una orden de compra con sus totales.
type Orden struct {
	ID             int       `json:"id_orden_compra"`
	IDProveedor    int       `json:"id_proveedor"`
	Proveedor      string    `json:"proveedor,omitempty"` // lo pone catalogo
	AlmacenDestino int       `json:"id_almacen_destino"`
	IDEmpleado     int       `json:"id_empleado"`
	FechaOrden     time.Time `json:"fecha_orden"`
	FechaEstimada  time.Time `json:"fecha_estimada"`
	Estado         string    `json:"estado"`
	Productos      int       `json:"productos"`
	TotalCentavos  int64     `json:"total_centavos"`
}

// Ordenes devuelve las ordenes (opcional: de un estado), con cuantos
// productos tienen y cuanto suman (cantidad x costo).
func (s *Servicio) Ordenes(ctx context.Context, estado string) ([]Orden, error) {
	rows, err := s.db.Query(ctx, `
		SELECT o.id_orden_compra, o.id_proveedor, o.id_almacen_destino, o.id_empleado,
		       o.fecha_orden, o.fecha_estimada, o.estado,
		       count(d.id_producto)::int,
		       COALESCE(sum(d.cantidad_solicitada * d.costo_unitario) * 100, 0)::bigint
		FROM compras.ordenes_compra o
		LEFT JOIN compras.detalle_orden_compra d ON d.id_orden_compra = o.id_orden_compra
		WHERE $1 = '' OR o.estado = $1
		GROUP BY o.id_orden_compra
		ORDER BY o.fecha_orden DESC, o.id_orden_compra DESC`, estado)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Orden, error) {
		var o Orden
		err := row.Scan(&o.ID, &o.IDProveedor, &o.AlmacenDestino, &o.IDEmpleado, &o.FechaOrden,
			&o.FechaEstimada, &o.Estado, &o.Productos, &o.TotalCentavos)
		return o, err
	})
}

// Linea es un producto de una orden: lo pedido y lo que ya llego.
type Linea struct {
	IDProducto            int    `json:"id_producto"`
	Producto              string `json:"producto,omitempty"` // lo pone catalogo
	CantidadSolicitada    int    `json:"cantidad_solicitada"`
	CantidadRecibida      int    `json:"cantidad_recibida"`
	CantidadPendiente     int    `json:"cantidad_pendiente"`
	CostoUnitarioCentavos int64  `json:"costo_unitario_centavos"`
}

// Detalle devuelve una orden y sus lineas. lo recibido suma solo las
// recepciones REGISTRADAS (las ANULADAS no cuentan).
func (s *Servicio) Detalle(ctx context.Context, id int) (Orden, []Linea, error) {
	ordenes, err := s.ordenPorID(ctx, id)
	if err != nil {
		return Orden{}, nil, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT d.id_producto, d.cantidad_solicitada,
		       COALESCE(r.recibida, 0)::int,
		       (d.costo_unitario * 100)::bigint
		FROM compras.detalle_orden_compra d
		LEFT JOIN (
		    SELECT dr.id_producto, sum(dr.cantidad_recibida) AS recibida
		    FROM compras.recepciones_compra rc
		    JOIN compras.detalle_recepcion dr ON dr.id_recepcion = rc.id_recepcion
		    WHERE rc.id_orden_compra = $1 AND rc.estado = 'REGISTRADA'
		    GROUP BY dr.id_producto
		) r ON r.id_producto = d.id_producto
		WHERE d.id_orden_compra = $1
		ORDER BY d.id_producto`, id)
	if err != nil {
		return Orden{}, nil, err
	}
	lineas, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Linea, error) {
		var l Linea
		err := row.Scan(&l.IDProducto, &l.CantidadSolicitada, &l.CantidadRecibida, &l.CostoUnitarioCentavos)
		l.CantidadPendiente = max(l.CantidadSolicitada-l.CantidadRecibida, 0)
		return l, err
	})
	return ordenes, lineas, err
}

func (s *Servicio) ordenPorID(ctx context.Context, id int) (Orden, error) {
	var o Orden
	err := s.db.QueryRow(ctx, `
		SELECT o.id_orden_compra, o.id_proveedor, o.id_almacen_destino, o.id_empleado,
		       o.fecha_orden, o.fecha_estimada, o.estado,
		       (SELECT count(*) FROM compras.detalle_orden_compra d WHERE d.id_orden_compra = o.id_orden_compra)::int,
		       (SELECT COALESCE(sum(d.cantidad_solicitada * d.costo_unitario) * 100, 0)
		        FROM compras.detalle_orden_compra d WHERE d.id_orden_compra = o.id_orden_compra)::bigint
		FROM compras.ordenes_compra o
		WHERE o.id_orden_compra = $1`, id).
		Scan(&o.ID, &o.IDProveedor, &o.AlmacenDestino, &o.IDEmpleado, &o.FechaOrden,
			&o.FechaEstimada, &o.Estado, &o.Productos, &o.TotalCentavos)
	if errors.Is(err, pgx.ErrNoRows) {
		return o, ErrNoExiste
	}
	return o, err
}

// Recepcion es una entrega de una orden de compra.
type Recepcion struct {
	ID               int       `json:"id_recepcion"`
	IDOrdenCompra    int       `json:"id_orden_compra"`
	IDAlmacenDestino int       `json:"id_almacen_destino"`
	FechaRecepcion   time.Time `json:"fecha_recepcion"`
	Estado           string    `json:"estado"`
}

// LineaRecepcion es lo que llego de un producto.
type LineaRecepcion struct {
	IDProducto int    `json:"id_producto"`
	Producto   string `json:"producto,omitempty"` // lo pone catalogo
	Cantidad   int    `json:"cantidad_recibida"`
}

// NuevaRecepcion es lo que manda el navegador, ya validado por el handler.
type NuevaRecepcion struct {
	Fecha  *time.Time
	Lineas []LineaRecepcion
}

// CrearRecepcion guarda la recepcion y recalcula el estado de la orden
// (PARCIAL o RECIBIDA) en UNA transaccion. el ingreso al inventario es un
// paso aparte, porque vive en otra base: el handler lo hace despues.
func (s *Servicio) CrearRecepcion(ctx context.Context, idOrden int, nr NuevaRecepcion) (Recepcion, []LineaRecepcion, error) {
	var rec Recepcion
	var lineas []LineaRecepcion

	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var estado string
		err := tx.QueryRow(ctx, `
			SELECT estado, id_almacen_destino
			FROM compras.ordenes_compra
			WHERE id_orden_compra = $1
			FOR UPDATE`, idOrden).Scan(&estado, &rec.IDAlmacenDestino)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoExiste
		}
		if err != nil {
			return err
		}
		if estado == "CANCELADA" {
			return ErrCancelada
		}
		if estado == "RECIBIDA" {
			return ErrCompleta
		}

		// lo pedido y lo ya recibido por producto, dentro de la transaccion
		rows, err := tx.Query(ctx, `
			SELECT d.id_producto, d.cantidad_solicitada, COALESCE(r.recibida, 0)::int
			FROM compras.detalle_orden_compra d
			LEFT JOIN (
			    SELECT dr.id_producto, sum(dr.cantidad_recibida) AS recibida
			    FROM compras.recepciones_compra rc
			    JOIN compras.detalle_recepcion dr ON dr.id_recepcion = rc.id_recepcion
			    WHERE rc.id_orden_compra = $1 AND rc.estado = 'REGISTRADA'
			    GROUP BY dr.id_producto
			) r ON r.id_producto = d.id_producto
			WHERE d.id_orden_compra = $1`, idOrden)
		if err != nil {
			return err
		}
		type pendiente struct{ solicitada, recibida int }
		pedido := map[int]pendiente{}
		for rows.Next() {
			var producto, solicitada, recibida int
			if err := rows.Scan(&producto, &solicitada, &recibida); err != nil {
				rows.Close()
				return err
			}
			pedido[producto] = pendiente{solicitada, recibida}
		}
		if err := rows.Err(); err != nil {
			return err
		}

		if len(nr.Lineas) == 0 {
			return fmt.Errorf("%w: agrega al menos un producto a la recepcion", ErrCantidadInvalida)
		}
		vistos := map[int]bool{}
		for _, l := range nr.Lineas {
			if l.IDProducto <= 0 || l.Cantidad <= 0 {
				return fmt.Errorf("%w: revisa que el producto y la cantidad sean correctos", ErrCantidadInvalida)
			}
			if vistos[l.IDProducto] {
				return fmt.Errorf("%w: el producto %d aparece dos veces en la recepcion", ErrCantidadInvalida, l.IDProducto)
			}
			vistos[l.IDProducto] = true
			p, ok := pedido[l.IDProducto]
			if !ok {
				return fmt.Errorf("%w (producto %d)", ErrProductoNoEnOrden, l.IDProducto)
			}
			if l.Cantidad > p.solicitada-p.recibida {
				return fmt.Errorf("%w: del producto %d solo quedan %d pendientes y estas recibiendo %d",
					ErrCantidadInvalida, l.IDProducto, p.solicitada-p.recibida, l.Cantidad)
			}
		}

		err = tx.QueryRow(ctx, `
			INSERT INTO compras.recepciones_compra (id_orden_compra, fecha_recepcion, estado)
			VALUES ($1, COALESCE($2::date, CURRENT_DATE), 'REGISTRADA')
			RETURNING id_recepcion, id_orden_compra, fecha_recepcion, estado`,
			idOrden, nr.Fecha).
			Scan(&rec.ID, &rec.IDOrdenCompra, &rec.FechaRecepcion, &rec.Estado)
		if err != nil {
			return err
		}

		lote := &pgx.Batch{}
		for _, l := range nr.Lineas {
			lote.Queue(`
				INSERT INTO compras.detalle_recepcion (id_recepcion, id_producto, cantidad_recibida)
				VALUES ($1, $2, $3)`, rec.ID, l.IDProducto, l.Cantidad)
			lineas = append(lineas, LineaRecepcion{IDProducto: l.IDProducto, Cantidad: l.Cantidad})
			p := pedido[l.IDProducto]
			p.recibida += l.Cantidad
			pedido[l.IDProducto] = p
		}
		if err := tx.SendBatch(ctx, lote).Close(); err != nil {
			return err
		}

		// si ya llego todo lo pedido, la orden queda RECIBIDA; si no, PARCIAL
		nuevo := "RECIBIDA"
		for _, p := range pedido {
			if p.recibida < p.solicitada {
				nuevo = "PARCIAL"
				break
			}
		}
		if nuevo != estado {
			_, err = tx.Exec(ctx, `
				UPDATE compras.ordenes_compra SET estado = $2
				WHERE id_orden_compra = $1`, idOrden, nuevo)
			if err != nil {
				return err
			}
		}
		return nil
	})
	return rec, lineas, err
}

// RecepcionPorID devuelve una recepcion con su detalle. se usa para
// reintentar el ingreso al inventario si ese servicio estaba caido.
func (s *Servicio) RecepcionPorID(ctx context.Context, idOrden, idRecepcion int) (Recepcion, []LineaRecepcion, error) {
	var rec Recepcion
	err := s.db.QueryRow(ctx, `
		SELECT r.id_recepcion, r.id_orden_compra, r.fecha_recepcion, r.estado, o.id_almacen_destino
		FROM compras.recepciones_compra r
		JOIN compras.ordenes_compra o ON o.id_orden_compra = r.id_orden_compra
		WHERE r.id_recepcion = $1 AND r.id_orden_compra = $2`, idRecepcion, idOrden).
		Scan(&rec.ID, &rec.IDOrdenCompra, &rec.FechaRecepcion, &rec.Estado, &rec.IDAlmacenDestino)
	if errors.Is(err, pgx.ErrNoRows) {
		return rec, nil, ErrNoExiste
	}
	if err != nil {
		return rec, nil, err
	}
	if rec.Estado != "REGISTRADA" {
		return rec, nil, fmt.Errorf("%w: la recepcion esta %s", ErrCantidadInvalida, rec.Estado)
	}

	rows, err := s.db.Query(ctx, `
		SELECT id_producto, cantidad_recibida
		FROM compras.detalle_recepcion
		WHERE id_recepcion = $1
		ORDER BY id_producto`, idRecepcion)
	if err != nil {
		return rec, nil, err
	}
	lineas, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (LineaRecepcion, error) {
		var l LineaRecepcion
		err := row.Scan(&l.IDProducto, &l.Cantidad)
		return l, err
	})
	return rec, lineas, err
}
