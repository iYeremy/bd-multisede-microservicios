package inventarios

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/iYeremy/bd-multisede-microservicios/backend/internal/plataforma"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Rutas cuelga las rutas de inventarios.
//
//	GET  /api/inventarios/mi-sede[?bajos=true]              el fragmento de tu sede
//	GET  /api/inventarios/transferencias[?estado=DESPACHADA]
//	GET  /api/inventarios/transferencias/{id}              una transferencia con su detalle
//	POST /api/inventarios/transferencias/{id}/despachar     SOLICITADA -> DESPACHADA
//	POST /api/inventarios/transferencias/{id}/recibir       DESPACHADA -> RECIBIDA
//	POST /interno/existencias/ingreso                       ingreso idempotente (otros servicios)
func Rutas(mux *http.ServeMux, db *pgxpool.Pool, cfg plataforma.Config) {
	h := &handlers{s: &Servicio{db: db}, cli: plataforma.NuevoClienteInterno(cfg.TokenInterno)}
	roles := []string{plataforma.RolInventario, plataforma.RolAdmin}
	mux.HandleFunc("GET /api/inventarios/mi-sede", plataforma.ConRol(h.miSede, roles...))
	mux.HandleFunc("GET /api/inventarios/transferencias", plataforma.ConRol(h.transferencias, roles...))
	mux.HandleFunc("GET /api/inventarios/transferencias/{id}", plataforma.ConRol(h.transferencia, roles...))
	mux.HandleFunc("POST /api/inventarios/transferencias/{id}/despachar", plataforma.ConRol(h.despachar, roles...))
	mux.HandleFunc("POST /api/inventarios/transferencias/{id}/recibir", plataforma.ConRol(h.recibir, roles...))
	mux.HandleFunc("POST /interno/existencias/ingreso", plataforma.SoloInterno(cfg.TokenInterno, h.ingreso))
}

type handlers struct {
	s   *Servicio
	cli *plataforma.ClienteInterno
}

func (h *handlers) miSede(w http.ResponseWriter, r *http.Request, u plataforma.Usuario) {
	sede, ok := plataforma.SedeDe(r, u)
	tabla, err := Fragmento(sede)
	if !ok || err != nil {
		plataforma.ResponderError(w, http.StatusBadRequest, "sede invalida")
		return
	}
	items, err := h.s.Existencias(r.Context(), sede, r.URL.Query().Get("bajos") == "true")
	if err != nil {
		plataforma.ErrorDB(w, r, err)
		return
	}

	// los nombres viven en catalogo: se piden todos en UNA llamada. si
	// catalogo no responde, se devuelve igual, con ids y un aviso (degradar)
	ids := make([]int, len(items))
	for i, e := range items {
		ids[i] = e.IDProducto
	}
	nombres, err := h.nombresProductos(r, ids)
	catalogoOK := err == nil
	for i := range items {
		items[i].Producto = nombres[items[i].IDProducto]
	}

	resp := map[string]any{
		"sede": sede, "fragmento": strings.ReplaceAll(tabla, `"`, ""),
		"catalogo_disponible": catalogoOK, "filas": len(items), "existencias": items,
	}
	if !catalogoOK {
		resp["aviso"] = "Catalogo no responde: se muestran los ids de producto sin nombre"
	}
	h.cli.Auditar(r, u, "SELECT", strings.ReplaceAll(tabla, `"`, ""))
	plataforma.ResponderJSON(w, http.StatusOK, resp)
}

func (h *handlers) transferencias(w http.ResponseWriter, r *http.Request, u plataforma.Usuario) {
	ts, err := h.s.Transferencias(r.Context(), r.URL.Query().Get("estado"))
	if err != nil {
		plataforma.ErrorDB(w, r, err)
		return
	}
	ids := []int{}
	for _, t := range ts {
		ids = append(ids, t.AlmacenOrigen, t.AlmacenDestino)
	}
	nombres, err := h.nombresAlmacenes(r, ids)
	for i := range ts {
		ts[i].NombreOrigen = nombres[ts[i].AlmacenOrigen]
		ts[i].NombreDestino = nombres[ts[i].AlmacenDestino]
	}
	resp := map[string]any{"catalogo_disponible": err == nil, "filas": len(ts), "transferencias": ts}
	if err != nil {
		resp["aviso"] = "Catalogo no responde: se muestran los ids de almacen sin nombre"
	}
	plataforma.ResponderJSON(w, http.StatusOK, resp)
}

func (h *handlers) transferencia(w http.ResponseWriter, r *http.Request, u plataforma.Usuario) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		plataforma.ResponderError(w, http.StatusBadRequest, "id de transferencia invalido")
		return
	}
	t, lineas, err := h.s.Transferencia(r.Context(), id)
	if errors.Is(err, ErrNoExiste) {
		plataforma.ResponderError(w, http.StatusNotFound, "la transferencia no existe")
		return
	}
	if err != nil {
		plataforma.ErrorDB(w, r, err)
		return
	}

	almacenes, err1 := h.nombresAlmacenes(r, []int{t.AlmacenOrigen, t.AlmacenDestino})
	t.NombreOrigen = almacenes[t.AlmacenOrigen]
	t.NombreDestino = almacenes[t.AlmacenDestino]
	ids := make([]int, len(lineas))
	for i, l := range lineas {
		ids[i] = l.IDProducto
	}
	productos, err2 := h.nombresProductos(r, ids)
	for i := range lineas {
		lineas[i].Producto = productos[lineas[i].IDProducto]
	}

	resp := map[string]any{"transferencia": t, "lineas": lineas, "catalogo_disponible": err1 == nil && err2 == nil}
	if err1 != nil || err2 != nil {
		resp["aviso"] = "Catalogo no responde: se muestran los ids sin nombre"
	}
	plataforma.ResponderJSON(w, http.StatusOK, resp)
}

func (h *handlers) despachar(w http.ResponseWriter, r *http.Request, u plataforma.Usuario) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		plataforma.ResponderError(w, http.StatusBadRequest, "id de transferencia invalido")
		return
	}
	t, _, err := h.s.Transferencia(r.Context(), id)
	if errors.Is(err, ErrNoExiste) {
		plataforma.ResponderError(w, http.StatusNotFound, "la transferencia no existe")
		return
	}
	if err != nil {
		plataforma.ErrorDB(w, r, err)
		return
	}

	// para descontar hay que saber en que fragmento esta el almacen de origen
	sede, err := h.sedeDeAlmacen(r, t.AlmacenOrigen)
	if err != nil {
		plataforma.ResponderError(w, http.StatusServiceUnavailable, "Catalogo no disponible: no se puede ubicar el almacen de origen")
		return
	}
	// el rol de inventario solo mueve su propia sede; el admin, cualquiera
	if u.Rol != plataforma.RolAdmin && u.Sede != sede {
		plataforma.ResponderError(w, http.StatusForbidden, "Solo puedes despachar desde tu sede")
		return
	}
	t, err = h.s.Despachar(r.Context(), id, sede)
	switch {
	case errors.Is(err, ErrNoExiste):
		plataforma.ResponderError(w, http.StatusNotFound, "la transferencia no existe")
		return
	case errors.Is(err, ErrEstadoInvalido):
		plataforma.ResponderError(w, http.StatusConflict, err.Error())
		return
	case errors.Is(err, ErrStockInsuficiente):
		plataforma.ResponderError(w, http.StatusConflict, err.Error())
		return
	case err != nil:
		plataforma.ErrorDB(w, r, err)
		return
	}
	h.cli.Auditar(r, u, "UPDATE", "inventarios.transferencias")
	plataforma.ResponderJSON(w, http.StatusOK, map[string]any{"transferencia": t})
}

type solicitudRecibir struct {
	Lineas []struct {
		IDProducto       int `json:"id_producto"`
		CantidadRecibida int `json:"cantidad_recibida"`
	} `json:"lineas"`
}

func (h *handlers) recibir(w http.ResponseWriter, r *http.Request, u plataforma.Usuario) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		plataforma.ResponderError(w, http.StatusBadRequest, "id de transferencia invalido")
		return
	}

	// el cuerpo es opcional: sin lineas se recibe todo lo enviado
	var sp solicitudRecibir
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&sp); err != nil && !errors.Is(err, io.EOF) {
		plataforma.ResponderError(w, http.StatusBadRequest, "json invalido")
		return
	}
	cantidades := map[int]int{}
	for _, l := range sp.Lineas {
		if l.IDProducto <= 0 || l.CantidadRecibida < 0 {
			plataforma.ResponderError(w, http.StatusBadRequest, "revisa que el producto y la cantidad sean correctos")
			return
		}
		if _, repetido := cantidades[l.IDProducto]; repetido {
			plataforma.ResponderError(w, http.StatusBadRequest, "el producto "+strconv.Itoa(l.IDProducto)+" aparece dos veces en la lista")
			return
		}
		cantidades[l.IDProducto] = l.CantidadRecibida
	}

	t, _, err := h.s.Transferencia(r.Context(), id)
	if errors.Is(err, ErrNoExiste) {
		plataforma.ResponderError(w, http.StatusNotFound, "la transferencia no existe")
		return
	}
	if err != nil {
		plataforma.ErrorDB(w, r, err)
		return
	}
	sede, err := h.sedeDeAlmacen(r, t.AlmacenDestino)
	if err != nil {
		plataforma.ResponderError(w, http.StatusServiceUnavailable, "Catalogo no disponible: no se puede ubicar el almacen de destino")
		return
	}
	// el rol de inventario solo recibe en su propia sede; el admin, cualquiera
	if u.Rol != plataforma.RolAdmin && u.Sede != sede {
		plataforma.ResponderError(w, http.StatusForbidden, "Solo puedes recibir en tu sede")
		return
	}

	t, err = h.s.Recibir(r.Context(), id, sede, cantidades)
	switch {
	case errors.Is(err, ErrNoExiste):
		plataforma.ResponderError(w, http.StatusNotFound, "la transferencia no existe")
		return
	case errors.Is(err, ErrEstadoInvalido):
		plataforma.ResponderError(w, http.StatusConflict, err.Error())
		return
	case errors.Is(err, ErrProductoInvalido):
		plataforma.ResponderError(w, http.StatusBadRequest, err.Error())
		return
	case err != nil:
		plataforma.ErrorDB(w, r, err)
		return
	}
	h.cli.Auditar(r, u, "UPDATE", "inventarios.transferencias")
	plataforma.ResponderJSON(w, http.StatusOK, map[string]any{"transferencia": t})
}

// ingreso es la puerta interna para que otro servicio (compras) sume
// existencias. la referencia hace que reintentar no duplique el ingreso.
func (h *handlers) ingreso(w http.ResponseWriter, r *http.Request) {
	var in Ingreso
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		plataforma.ResponderError(w, http.StatusBadRequest, "json invalido")
		return
	}
	if in.Referencia == "" || len(in.Referencia) > 80 {
		plataforma.ResponderError(w, http.StatusBadRequest, "falta la referencia")
		return
	}
	if _, err := Fragmento(in.Sede); err != nil || in.Almacen <= 0 {
		plataforma.ResponderError(w, http.StatusBadRequest, "sede o almacen invalido")
		return
	}
	if len(in.Lineas) == 0 {
		plataforma.ResponderError(w, http.StatusBadRequest, "agrega al menos un producto al ingreso")
		return
	}
	if len(in.Lineas) > 200 {
		plataforma.ResponderError(w, http.StatusBadRequest, "un ingreso no puede tener mas de 200 productos")
		return
	}
	vistos := map[int]bool{}
	for _, l := range in.Lineas {
		if l.IDProducto <= 0 || l.Cantidad <= 0 {
			plataforma.ResponderError(w, http.StatusBadRequest, "revisa que el producto y la cantidad sean correctos")
			return
		}
		if vistos[l.IDProducto] {
			plataforma.ResponderError(w, http.StatusBadRequest, "el producto "+strconv.Itoa(l.IDProducto)+" aparece dos veces en el ingreso")
			return
		}
		vistos[l.IDProducto] = true
	}

	aplicada, err := h.s.AplicarIngreso(r.Context(), in)
	if errors.Is(err, ErrSedeInvalida) {
		plataforma.ResponderError(w, http.StatusBadRequest, "sede invalida")
		return
	}
	if err != nil {
		plataforma.ErrorDB(w, r, err)
		return
	}
	plataforma.ResponderJSON(w, http.StatusOK, map[string]any{"aplicado": aplicada, "referencia": in.Referencia})
}

// sedeDeAlmacen pregunta a catalogo a que sede pertenece un almacen.
func (h *handlers) sedeDeAlmacen(r *http.Request, idAlmacen int) (int, error) {
	var as []almacenCatalogo
	err := h.pedirPorIds(r.Context(), r, "/interno/almacenes", []int{idAlmacen}, &as)
	if err != nil {
		return 0, err
	}
	for _, a := range as {
		if a.ID == idAlmacen {
			return a.IDSede, nil
		}
	}
	return 0, ErrSedeInvalida
}

// lo que este servicio necesita de catalogo. se define aqui su propia
// version de "producto" (solo los campos que usa) en vez de importar el
// codigo de catalogo: asi catalogo puede cambiar por dentro sin romper esto.
type productoCatalogo struct {
	ID     int    `json:"id_producto"`
	Nombre string `json:"nombre"`
}

type almacenCatalogo struct {
	ID     int    `json:"id_almacen"`
	IDSede int    `json:"id_sede"`
	Nombre string `json:"nombre"`
}

func (h *handlers) nombresProductos(r *http.Request, ids []int) (map[int]string, error) {
	var ps []productoCatalogo
	err := h.pedirPorIds(r.Context(), r, "/interno/productos", ids, &ps)
	m := map[int]string{}
	for _, p := range ps {
		m[p.ID] = p.Nombre
	}
	return m, err
}

func (h *handlers) nombresAlmacenes(r *http.Request, ids []int) (map[int]string, error) {
	var as []almacenCatalogo
	err := h.pedirPorIds(r.Context(), r, "/interno/almacenes", ids, &as)
	m := map[int]string{}
	for _, a := range as {
		m[a.ID] = a.Nombre
	}
	return m, err
}

// pedirPorIds arma ?ids=1,2,3 (sin repetidos) y llama a catalogo.
func (h *handlers) pedirPorIds(ctx context.Context, r *http.Request, ruta string, ids []int, destino any) error {
	if len(ids) == 0 {
		return nil
	}
	vistos := map[int]bool{}
	partes := []string{}
	for _, id := range ids {
		if !vistos[id] {
			vistos[id] = true
			partes = append(partes, strconv.Itoa(id))
		}
	}
	return h.cli.Get(ctx, "catalogo", ruta+"?ids="+strings.Join(partes, ","), r.Header.Get(plataforma.HeaderRequestID), destino)
}
