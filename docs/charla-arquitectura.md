# Charla de arquitectura (5 min) y preguntas frecuentes

## La idea en una frase

Un **gateway** es la única puerta; detrás hay **6 microservicios** con **6 bases de datos
independientes**. Inventarios y pedidos están **partidos por sede**; reportes los junta con
`dblink` en **vistas materializadas**. La seguridad se aplica en **tres capas**: sesión, servicio y
permisos de PostgreSQL.

## El dibujo

```
navegador
   │  cookie de sesión
   ▼
gateway :8080 ──────────────► identidad        (quién eres, rol, sede)
   │  X-Usuario-* (los pone el gateway, no el cliente)
   ├──► catálogo     ── andina_catalogo
   ├──► ventas       ── andina_ventas       (pedidos partidos por sede)
   ├──► compras      ── andina_compras
   ├──► inventarios  ── andina_inventarios  (existencias partidas por sede)
   └──► reportes     ── andina_reportes ── dblink ──► las otras 5 bases
                                             └── vistas materializadas
```

Cada servicio se conecta **solo a su instancia**, con su usuario `svc_<servicio>`. Lo único
publicado es el gateway; los puertos `8101…8106` y PostgreSQL no se alcanzan desde afuera.

## Guion de 5 minutos

### 0:00–1:00 · Qué hay

- “Una empresa con 4 sedes: Bogotá, Medellín, Cali y el CEDI de Funza.”
- “7 programas en Go: el gateway y un servicio por dominio. 6 instancias de PostgreSQL.”
- “El gateway valida la sesión con identidad, pone la identidad en los encabezados y enruta.
  El cliente nunca decide su rol.”
- Mostrar `#/estado` (si se está en la demo) o el diagrama.

### 1:00–2:00 · Por qué 6 bases y cómo se fragmenta

- “Cada servicio es dueño de sus datos. Ventas no puede leer la base de inventarios: se lo pide
  por HTTP.”
- “Lo operacional está partido por sede: `ventas.ped_bogota`, `ped_medellin`, `ped_cali`,
  `ped_cedi`; lo mismo `det_ped_*` y `inventarios.inv_*`.”
- “Cada tabla tiene `CHECK (id_sede = n)` y su clave incluye la sede. Así una fila no puede caer
  en el fragmento equivocado ni duplicarse.”
- “La consulta individual lee un fragmento; la consolidada usa `UNION ALL`.”

### 2:00–3:00 · Reportes y el precio de juntar

- “`andina_reportes` no tiene tablas de negocio: tiene vistas materializadas.”
- “Con `dblink` consulta las otras bases, porque PostgreSQL no permite `SELECT` entre bases.”
- “Se refrescan cada pocos minutos o con `POST /api/reportes/refrescar` (solo admin).”
- “Es **consistencia eventual**: un pedido recién creado puede no estar en el reporte hasta el
  siguiente refresco. La demo lo muestra: crear, refrescar, aparecer.”
- “El costo: reportes conoce el esquema de los demás. La alternativa limpia son eventos/ETL, que
  quedaron como extensión.”

### 3:00–4:00 · Seguridad e integridad

- “Tres capas: el gateway valida la cookie; el servicio revisa rol y sede; PostgreSQL tiene roles
  y `GRANT` por tabla o vista. Si el servicio pidiera de más, la base también lo frena.”
- “La sede de un vendedor o de inventario **sale de la sesión**, no de un parámetro. Solo el
  administrador puede pedir `?sede=N`.”
- “Transacciones para lo que no puede quedar a medias: un despacho resta todas las líneas o
  ninguna; un pago bloquea el pedido con `FOR UPDATE` para que dos pagos no se salten el saldo.”
- “Integridad declarativa: `CHECK` de existencia no negativa, claves foráneas, `UNIQUE`.”
- “Idempotencia donde cruza servicios: la recepción de compras llama a inventarios con la
  referencia `recepcion:<id>`; si se reintenta, `inventarios.aplicaciones` lo detecta y no suma
  dos veces.”
- “El gateway borra cualquier `X-Usuario-*` que mande el cliente; hay una prueba de eso.”

### 4:00–5:00 · Límites y siguiente paso

- “Sesiones en memoria de identidad: si se reinicia, todos vuelven a entrar. En producción,
  Redis o una tabla.”
- “`dblink` entra con el dueño de cada base: tiene más permisos de los que necesita. Lo correcto
  es un usuario de solo lectura por instancia.”
- “No hay RLS; el aislamiento por sede se hace con fragmentos, roles y `GRANT`. RLS sería el
  siguiente nivel.”
- “No hay migraciones ni `REFRESH CONCURRENTLY`; el proyecto se reconstruye con scripts.”
- “Cierre: la base no es un apéndice del backend; las restricciones, los permisos y la
  fragmentación son parte del diseño y están probados.”

## Números para recordar

| Dato | Valor |
| --- | --- |
| Sedes | 4 (Bogotá, Medellín, Cali, CEDI Funza) |
| Microservicios / bases | 6 + gateway / 6 instancias |
| Pruebas de base | 40 |
| Pruebas de punta a punta | 53 (todas por el gateway) |
| Tiempo de carga local | ~40 s (`scripts/correr.sh` + `scripts/backend.sh`) |
| Refresco de reportes | `REFRESCO_MINUTOS` (5 por defecto) |

## Preguntas frecuentes (Q&A)

**¿Por qué no una sola base con seis esquemas?**
Porque el enunciado pide microservicios y el proyecto quería mostrar el límite real: en PostgreSQL
una consulta no puede leer otra base. Eso obliga a decidir entre llamadas HTTP, `dblink` o ETL. La
rama principal usa `dblink`; la rama `feat/microservicios-reales` explora ETL por CSV.

**¿No es contradictorio que reportes use `dblink`?**
Sí, es el compromiso consciente. Reportes queda acoplado al esquema de los demás y entra con un
usuario con más permisos de los necesarios. La solución de producción son eventos o ETL; se dejó
documentado como limitación.

**¿Cómo se mantiene la consistencia entre compras e inventarios?**
No hay transacción distribuida. Compras guarda la recepción y llama a inventarios por HTTP con una
referencia única. Si inventarios está caído, la recepción queda guardada con
`inventario_aplicado:false` y se reintenta; la referencia evita duplicar.

**¿Qué pasa si se cae un servicio?**
El gateway lo reporta en `/salud` y la página Servicios lo muestra. Las lecturas que no dependen de
él siguen; las escrituras que lo necesitan devuelven `503` y no dejan datos a medias. Hay pruebas
con catálogo apagado: crear un pedido da `503`, listar pedidos sigue con un aviso.

**¿Cómo evitan stock negativo?**
Tres cosas a la vez: `CHECK (existencia_actual >= 0)` en la tabla, `UPDATE ... WHERE
existencia_actual >= cantidad` y una transacción. Si una línea no alcanza, `RowsAffected()` es 0 y
se hace rollback de todo el despacho.

**¿Cómo evitan despachar o recibir dos veces?**
La transferencia se lee con `FOR UPDATE` y se revisa el estado dentro de la transacción. El segundo
intento ve `DESPACHADA`/`RECIBIDA` y responde `409`. Lo mismo aplica a los pagos y a los estados
del pedido.

**¿Dos pagos simultáneos pueden superar el total?**
No. `RegistrarPago` bloquea la fila del pedido con `FOR UPDATE`, suma los pagos confirmados dentro
de la misma transacción y rechaza con `409` si se pasa. Los pagos `PENDIENTE` no cuentan para el
saldo.

**¿Cómo se impide que un vendedor vea otra sede?**
El servicio toma la sede de la sesión (`plataforma.SedeDe`), no de la URL. La única excepción es el
administrador con `?sede=N`. Además, el rol de base del vendedor solo tiene permisos sobre el
fragmento y las vistas de su sede. Se prueba con `403`.

**¿Y si alguien manda `X-Usuario-Rol: ADMINISTRADOR`?**
El gateway borra todos los `X-Usuario-*` que vengan del cliente y los reconstruye desde la sesión.
Hay una prueba explícita: el header falso no da permisos (`403`).

**¿Dónde viven las sesiones?**
En memoria de identidad, con vencimiento y bloqueo de 15 minutos tras 5 claves malas. Es suficiente
para una sola copia; con varias réplicas habría que usar Redis o una tabla.

**¿Por qué no usaron RLS?**
No era un requisito y el alcance lo dejaba fuera. El aislamiento se resolvió con fragmentos,
roles y `GRANT`, que además se puede verificar con `psql`. RLS sería una mejora natural.

**¿Cómo probaron todo?**
40 pruebas de base (`sql/08_pruebas/pruebas.sql`) y 53 de punta a punta
(`scripts/probar_backend.sh`), todas entrando por el gateway como un navegador. La salida real está
en `docs/evidencias-backend.txt`; el resumen, en `docs/matriz-pruebas.md`.

**¿Funciona en la nube?**
La versión anterior (31 pruebas) corrió en Docker contra Neon y en una VM de Azure contra Neon. Las
escrituras nuevas se probaron en local (53/53); el despliegue es el mismo, solo cambian las
variables de conexión.

**¿Qué harían con más tiempo?**
Eventos/ETL para reportes, usuario de solo lectura por instancia, sesiones en Redis, RLS,
migraciones numeradas y `REFRESH CONCURRENTLY`. Están en `docs/conclusiones.md`.
