# Guion de la presentación (20 minutos)

Reparto: **10 min de demo funcional + 5 min de arquitectura + 5 min de preguntas**.
La demo va de lo más conocido (un pedido) a lo más interesante (una escritura que cruza
servicios y un permiso que rechaza el servidor).

## 0. Antes de entrar (15 minutos antes)

```bash
# 1. apagar el backend (si está prendido) y dejar las bases limpias
scripts/backend.sh detener
scripts/correr.sh config/local.env

# 2. los 7 programas
scripts/backend.sh iniciar config/local.env

# 3. que todo responda
curl -s localhost:8080/salud | jq .
scripts/probar_backend.sh        # opcional, deja datos de prueba; si se corre, volver a cargar

# 4. el front
xdg-open http://localhost:8080
```

Dejar abiertas estas pestañas (se navega con `#/...`, sin recargar):

| Pestaña | URL | Para qué |
| --- | --- | --- |
| 1 | `http://localhost:8080/#/login` | entrar y salir con los usuarios de demo |
| 2 | `http://localhost:8080/#/estado` | mostrar los 6 servicios en verde al inicio y si algo falla |
| 3 | `http://localhost:8080/#/pedidos/70` | demo de ventas (después de entrar como `vendedor_cali`) |
| 4 | `http://localhost:8080/#/compras/60` | demo de compras (como `compras_cedi`) |
| 5 | `http://localhost:8080/#/transferencias/25` | demo de inventarios (como `inventario_cedi`) |
| 6 | `http://localhost:8080/#/transferencias/21` | demo del 403 (como `inventario_cali`) |

**Datos estables después de `scripts/correr.sh`:**

- Pedido **70**, sede Cali: `PENDIENTE`, total **$200.800**, sin pagos.
- Orden de compra **60**, destino Almacén Bogotá: `EMITIDA`, 2 productos con 70 pendientes cada uno.
- Transferencia **25**: `SOLICITADA`, CEDI → Medellín, 3 productos.
- Transferencia **21**: `SOLICITADA`, CEDI → Bogotá (para el 403 de Cali).

Los usuarios de demo están en la pantalla de login: basta hacer clic en el chip. La clave es
`<usuario>2026` (por ejemplo `vendedor_cali2026`).

## 1. Demo funcional (10 min)

### 0:00–1:00 · Abrir

- Pantalla de login: “cuatro sedes, seis microservicios, seis bases; cada sede ve lo suyo”.
- Entrar como **`admin_andina`** y abrir **Servicios** (`#/estado`): los 6 en verde.
- Decir: “todo lo que van a ver entra por el gateway; los servicios no están publicados”.
- No quedarse aquí: volver al login y salir.

### 1:00–4:00 · Ventas: pagar y mover el estado de un pedido

1. Entrar como **`vendedor_cali`** (chip).
2. Abrir **Pedidos** → pedido **70**. Mostrar que la página dice de qué fragmento sale:
   `ventas.ped_cali`.
3. Señalar el total **$200.800** y el saldo **$200.800**.
4. En **Registrar pago**, escribir **`50000`** (son $50.000), medio `transferencia`, estado
   `confirmado`, y guardar.
   - Esperado: “Pago N registrado. Queda un saldo de $150.800.”
5. Botón **Confirmar pedido** → el estado pasa a `CONFIRMADO` y aparecen `Marcar entregado` y
   `Anular pedido`.
6. Botón **Marcar entregado** → estado `ENTREGADO`, ya no hay botones.
7. Frase para la charla: “el front esconde botones, pero el que decide es el servicio: si mando
   el cambio por `curl`, igual lo rechaza”.

> Si se quiere mostrar que un pago no puede superar el saldo, escribir `999999999` en el valor:
> el servidor responde **409** y la página muestra “Ese cambio no se puede hacer”.

### 4:00–6:00 · Compras: una recepción parcial que suma inventario

1. Salir y entrar como **`compras_cedi`**.
2. Abrir **Compras** → orden **60**. Está `EMITIDA`; los dos productos tienen 70 pendientes.
   La orden la gestiona compras del CEDI, pero el almacén destino es el de **Bogotá**.
3. En **Registrar recepción**, dejar el primer producto en **`0`** y el segundo en **`1`**.
   Guardar.
   - Esperado: “Recepción N registrada. La orden se recalculó y el inventario del almacén destino
     ya tiene la mercancía.”
4. La orden queda en **`PARCIAL`**: recibido 0/1, falta 70/69.
5. Frase: “compras guarda la recepción y le pide a inventarios que sume en `inv_bogota` con la
   referencia `recepcion:N`. Si se reintenta, no suma dos veces”.

### 6:00–9:00 · Inventarios: despachar, recibir y el 403

1. Salir y entrar como **`inventario_cedi`**.
2. Abrir **Transferencias** → **25** (CEDI → Medellín). Está `SOLICITADA`.
3. **Despachar transferencia**.
   - Esperado: “Transferencia despachada. Se descontó del almacén de origen y queda en tránsito.”
   - El estado pasa a `DESPACHADA`.
4. Salir y entrar como **`inventario_medellin`**. Abrir la misma **25** y **Recibir transferencia**
   (deja las cantidades que trae).
   - Esperado: “Transferencia recibida. Se sumó al inventario de Almacén Medellín.”
   - Estado `RECIBIDA`.
5. **El 403 (30 s, no saltarlo):**
   - Salir y entrar como **`inventario_cali`**.
   - Abrir **Transferencias** → **21** (CEDI → Bogotá). El botón **Despachar** sí aparece, porque
     el front solo mira el rol y el estado.
   - Hacer clic. Mensaje rojo: **“No tienes permiso para hacer esto”**, con el detalle
     “Solo puedes despachar desde tu sede”.
   - Frase: “por eso la seguridad no está en esconder el botón: está en el servicio y en los
     permisos de la base”.

### 9:00–10:00 · Cierre y puente a arquitectura

- Entrar como **`admin_andina`** y abrir **Auditoría**: se ven los accesos y las escrituras de
  los últimos minutos, con usuario y rol.
- Decir: “cada escritura quedó en el fragmento que le tocaba y en la auditoría. Con eso cierro la
  demo; ahora les explico cómo está armado por dentro”.
- Si sobra tiempo: `#/reportes/vista_pedidos_consolidado` y refrescar; si no, se menciona.

## 2. Arquitectura (5 min)

El detalle está en [`charla-arquitectura.md`](charla-arquitectura.md). Orden sugerido:

1. **Minuto 1:** gateway + 6 servicios + 6 bases; una sola puerta pública.
2. **Minuto 2:** fragmentación por sede en inventarios y ventas; `CHECK (id_sede = n)`.
3. **Minuto 3:** reportes con `dblink` + vistas materializadas; consistencia eventual.
4. **Minuto 4:** seguridad e integridad: roles, `GRANT`, transacciones, idempotencia.
5. **Minuto 5:** límites y siguientes pasos.

## 3. Preguntas (5 min)

Las respuestas cortas están al final de [`charla-arquitectura.md`](charla-arquitectura.md).
Si una pregunta se alarga, ofrecer mostrar la evidencia en el repositorio:

- `backend/README.md` (rutas y contratos).
- `docs/matriz-pruebas.md` (40 de base + 53 de backend).
- `docs/evidencias-backend.txt` (salida real de las pruebas).
- `sql/06_roles/README.md` (matriz de permisos).

## Plan B

- **Se cayó un servicio:** abrir `#/estado`, mostrar el servicio en rojo y explicar qué sigue
  funcionando (la tabla `QUE_PASA` del front lo dice). Reiniciar con
  `scripts/backend.sh iniciar config/local.env`.
- **Los datos ya no están limpios:** `scripts/backend.sh detener`,
  `scripts/correr.sh config/local.env` y `scripts/backend.sh iniciar config/local.env`; en menos de
  un minuto vuelve el estado de la tabla de arriba. El `detener` es importante: si las bases se
  recrean con los servicios prendidos, quedan con conexiones viejas.
- **El navegador falla:** todo se puede mostrar con `curl` y las rutas del `backend/README.md`;
  los `id` de demo son 70, 60, 25 y 21.
- **No hay internet:** no hace falta; el front y los servicios corren local. Las fuentes del front
  se ven con la del sistema si Google Fonts no carga.
