package compras

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/iYeremy/bd-multisede-microservicios/backend/internal/plataforma"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Rutas cuelga las rutas de compras.
//
//	GET  /api/compras/ordenes[?estado=EMITIDA]
//	GET  /api/compras/ordenes/{id}                                  la orden con lo pedido y lo recibido
//	POST /api/compras/ordenes/{id}/recepciones                      registrar una entrega
//	POST /api/compras/ordenes/{id}/recepciones/{id_recepcion}/inventario   reintentar el ingreso
func Rutas(mux *http.ServeMux, db *pgxpool.Pool, cfg plataforma.Config) {
	h := &handlers{s: &Servicio{db: db}, cli: plataforma.NuevoClienteInterno(cfg.TokenInterno)}
	roles := []string{plataforma.RolCompras, plataforma.RolAdmin}
	mux.HandleFunc("GET /api/compras/ordenes", plataforma.ConRol(h.ordenes, roles...))
	mux.HandleFunc("GET /api/compras/ordenes/{id}", plataforma.ConRol(h.detalle, roles...))
	mux.HandleFunc("POST /api/compras/ordenes/{id}/recepciones", plataforma.ConRol(h.crearRecepcion, roles...))
	mux.HandleFunc("POST /api/compras/ordenes/{id}/recepciones/{id_recepcion}/inventario",
		plataforma.ConRol(h.aplicarInventarioHandler, roles...))
}

type handlers struct {
	s   *Servicio
	cli *plataforma.ClienteInterno
}

func (h *handlers) ordenes(w http.ResponseWriter, r *http.Request, u plataforma.Usuario) {
	lista, err := h.s.Ordenes(r.Context(), r.URL.Query().Get("estado"))
	if err != nil {
		plataforma.ErrorDB(w, r, err)
		return
	}
	ids := make([]int, len(lista))
	for i, o := range lista {
		ids[i] = o.IDProveedor
	}
	nombres, err := h.nombres(r, "/interno/proveedores", "id_proveedor", "razon_social", ids)
	for i := range lista {
		lista[i].Proveedor = nombres[lista[i].IDProveedor]
	}
	resp := map[string]any{"catalogo_disponible": err == nil, "filas": len(lista), "ordenes": lista}
	if err != nil {
		resp["aviso"] = "Catalogo no responde: se muestran los ids de proveedor sin nombre"
	}
	h.cli.Auditar(r, u, "SELECT", "compras.ordenes_compra")
	plataforma.ResponderJSON(w, http.StatusOK, resp)
}

func (h *handlers) detalle(w http.ResponseWriter, r *http.Request, u plataforma.Usuario) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		plataforma.ResponderError(w, http.StatusBadRequest, "id de orden invalido")
		return
	}
	o, lineas, err := h.s.Detalle(r.Context(), id)
	if errors.Is(err, ErrNoExiste) {
		plataforma.ResponderError(w, http.StatusNotFound, "la orden no existe")
		return
	}
	if err != nil {
		plataforma.ErrorDB(w, r, err)
		return
	}
	ids := []int{}
	for _, l := range lineas {
		ids = append(ids, l.IDProducto)
	}
	productos, err1 := h.nombres(r, "/interno/productos", "id_producto", "nombre", ids)
	for i := range lineas {
		lineas[i].Producto = productos[lineas[i].IDProducto]
	}
	proveedores, err2 := h.nombres(r, "/interno/proveedores", "id_proveedor", "razon_social", []int{o.IDProveedor})
	o.Proveedor = proveedores[o.IDProveedor]

	resp := map[string]any{"orden": o, "lineas": lineas, "catalogo_disponible": err1 == nil && err2 == nil}
	plataforma.ResponderJSON(w, http.StatusOK, resp)
}

// solicitudRecepcion es lo que manda el navegador.
type solicitudRecepcion struct {
	FechaRecepcion string `json:"fecha_recepcion"`
	Lineas         []struct {
		IDProducto int `json:"id_producto"`
		Cantidad   int `json:"cantidad_recibida"`
	} `json:"lineas"`
}

func (h *handlers) crearRecepcion(w http.ResponseWriter, r *http.Request, u plataforma.Usuario) {
	idOrden, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		plataforma.ResponderError(w, http.StatusBadRequest, "id de orden invalido")
		return
	}
	var sp solicitudRecepcion
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&sp); err != nil {
		plataforma.ResponderError(w, http.StatusBadRequest, "json invalido")
		return
	}
	var fecha *time.Time
	if sp.FechaRecepcion != "" {
		f, err := time.Parse("2006-01-02", sp.FechaRecepcion)
		if err != nil {
			plataforma.ResponderError(w, http.StatusBadRequest, "la fecha de recepcion debe ir en formato AAAA-MM-DD")
			return
		}
		fecha = &f
	}
	nr := NuevaRecepcion{Fecha: fecha}
	for _, l := range sp.Lineas {
		nr.Lineas = append(nr.Lineas, LineaRecepcion{IDProducto: l.IDProducto, Cantidad: l.Cantidad})
	}

	rec, lineas, err := h.s.CrearRecepcion(r.Context(), idOrden, nr)
	switch {
	case errors.Is(err, ErrNoExiste):
		plataforma.ResponderError(w, http.StatusNotFound, "la orden no existe")
		return
	case errors.Is(err, ErrCancelada), errors.Is(err, ErrCompleta):
		plataforma.ResponderError(w, http.StatusConflict, err.Error())
		return
	case errors.Is(err, ErrProductoNoEnOrden), errors.Is(err, ErrCantidadInvalida):
		plataforma.ResponderError(w, http.StatusBadRequest, err.Error())
		return
	case err != nil:
		plataforma.ErrorDB(w, r, err)
		return
	}

	// nombres de producto para la respuesta (si catalogo falla, solo ids)
	ids := make([]int, len(lineas))
	for i, l := range lineas {
		ids[i] = l.IDProducto
	}
	nombres, _ := h.nombres(r, "/interno/productos", "id_producto", "nombre", ids)
	for i := range lineas {
		lineas[i].Producto = nombres[lineas[i].IDProducto]
	}

	// el ingreso al inventario es otro servicio: si falla, la recepcion ya
	// quedo guardada y se puede reintentar sin duplicar el stock
	okInventario, errInventario := h.ingresarInventario(r, rec, lineas)
	h.cli.Auditar(r, u, "INSERT", "compras.recepciones_compra")

	resp := map[string]any{
		"recepcion": rec, "lineas": lineas, "inventario_aplicado": okInventario,
	}
	if !okInventario {
		resp["aviso"] = "La recepcion quedo guardada, pero inventarios no respondio: " +
			errInventario.Error() + ". Reintenta con POST /api/compras/ordenes/" +
			strconv.Itoa(rec.IDOrdenCompra) + "/recepciones/" + strconv.Itoa(rec.ID) + "/inventario"
	}
	plataforma.ResponderJSON(w, http.StatusCreated, resp)
}

func (h *handlers) aplicarInventarioHandler(w http.ResponseWriter, r *http.Request, u plataforma.Usuario) {
	idOrden, err1 := strconv.Atoi(r.PathValue("id"))
	idRecepcion, err2 := strconv.Atoi(r.PathValue("id_recepcion"))
	if err1 != nil || err2 != nil {
		plataforma.ResponderError(w, http.StatusBadRequest, "id de orden o recepcion invalido")
		return
	}
	rec, lineas, err := h.s.RecepcionPorID(r.Context(), idOrden, idRecepcion)
	switch {
	case errors.Is(err, ErrNoExiste):
		plataforma.ResponderError(w, http.StatusNotFound, "la recepcion no existe en esa orden")
		return
	case errors.Is(err, ErrCantidadInvalida):
		plataforma.ResponderError(w, http.StatusConflict, err.Error())
		return
	case err != nil:
		plataforma.ErrorDB(w, r, err)
		return
	}
	ok, err := h.ingresarInventario(r, rec, lineas)
	if !ok {
		plataforma.ResponderError(w, http.StatusServiceUnavailable, "Inventarios no disponible: "+err.Error())
		return
	}
	h.cli.Auditar(r, u, "UPDATE", "inventarios.aplicaciones")
	plataforma.ResponderJSON(w, http.StatusOK, map[string]any{
		"recepcion": rec, "inventario_aplicado": true,
	})
}

// ingresarInventario manda la recepcion a inventarios con una referencia
// idempotente ("recepcion:<id>"): reintentarla no suma dos veces.
func (h *handlers) ingresarInventario(r *http.Request, rec Recepcion, lineas []LineaRecepcion) (bool, error) {
	sede, err := h.sedeDeAlmacen(r, rec.IDAlmacenDestino)
	if err != nil {
		return false, fmt.Errorf("no se pudo ubicar el almacen %d: %w", rec.IDAlmacenDestino, err)
	}
	// la linea de inventarios pide "cantidad"; la de compras se llama
	// "cantidad_recibida": se traduce aqui para no acoplar los dos json
	lineasIngreso := make([]map[string]any, len(lineas))
	for i, l := range lineas {
		lineasIngreso[i] = map[string]any{"id_producto": l.IDProducto, "cantidad": l.Cantidad}
	}
	cuerpo := map[string]any{
		"referencia": fmt.Sprintf("recepcion:%d", rec.ID),
		"id_sede":    sede,
		"id_almacen": rec.IDAlmacenDestino,
		"lineas":     lineasIngreso,
	}
	var resp struct {
		Aplicado bool `json:"aplicado"`
	}
	err = h.cli.Post(r.Context(), "inventarios", "/interno/existencias/ingreso",
		r.Header.Get(plataforma.HeaderRequestID), cuerpo, &resp)
	if err != nil {
		return false, err
	}
	// si ya estaba aplicada, el reintento fue exitoso igual
	return true, nil
}

type almacenCatalogo struct {
	ID     int    `json:"id_almacen"`
	IDSede int    `json:"id_sede"`
	Nombre string `json:"nombre"`
}

// sedeDeAlmacen pregunta a catalogo a que sede pertenece un almacen.
func (h *handlers) sedeDeAlmacen(r *http.Request, idAlmacen int) (int, error) {
	var as []almacenCatalogo
	err := h.cli.Get(r.Context(), "catalogo", "/interno/almacenes?ids="+strconv.Itoa(idAlmacen),
		r.Header.Get(plataforma.HeaderRequestID), &as)
	if err != nil {
		return 0, err
	}
	for _, a := range as {
		if a.ID == idAlmacen {
			return a.IDSede, nil
		}
	}
	return 0, errors.New("el almacen no existe")
}

// nombres pide a catalogo una lista por ids y arma un mapa id -> nombre.
// recibe el nombre de los campos porque proveedores y productos los llaman
// distinto. usa map[string]any: solo necesitamos dos campos de cada fila.
func (h *handlers) nombres(r *http.Request, ruta, campoID, campoNombre string, ids []int) (map[int]string, error) {
	m := map[int]string{}
	if len(ids) == 0 {
		return m, nil
	}
	vistos := map[int]bool{}
	partes := []string{}
	for _, id := range ids {
		if !vistos[id] {
			vistos[id] = true
			partes = append(partes, strconv.Itoa(id))
		}
	}
	var filas []map[string]any
	err := h.cli.Get(r.Context(), "catalogo", ruta+"?ids="+strings.Join(partes, ","),
		r.Header.Get(plataforma.HeaderRequestID), &filas)
	for _, f := range filas {
		// los numeros de json llegan como float64
		if id, ok := f[campoID].(float64); ok {
			m[int(id)], _ = f[campoNombre].(string)
		}
	}
	return m, err
}
