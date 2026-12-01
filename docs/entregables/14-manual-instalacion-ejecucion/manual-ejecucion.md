# Manual de instalación y ejecución

Proyecto final de Bases de Datos · Comercializadora Andina S.A.S.

## 1. Qué necesito

Para ejecutar solo la parte de bases de datos:

- PostgreSQL 17 o superior, probado en PostgreSQL 18.
- La extensión `dblink`, que viene en el paquete *contrib* de PostgreSQL.
- `psql`.
- `bash`.

En local no hace falta Docker: las 6 instancias se levantan con un script.

Para ejecutar también el backend:

- Go 1.27 o superior, o Docker con `docker compose`.
- `curl` y `python3` si se quieren correr las pruebas del backend.

En la nube hace falta una cuenta de Neon. La configuración para ese caso está en `despliegue.md`.

> Los scripts usan comandos propios de psql como `\c`, `\ir`, `\getenv` y `\set`. Por eso se ejecutan con psql, no desde pgAdmin. pgAdmin sirve para revisar las bases después, pero no para correr el `run_all.sql`.

## 2. Cómo ejecutar todo en local

Desde la raíz del proyecto:

```bash
scripts/instancias_locales.sh iniciar
cp config/local.env.example config/local.env
scripts/correr.sh config/local.env
```

Si se quiere guardar la salida como evidencia:

```bash
scripts/correr.sh config/local.env > docs/evidencias.txt 2>&1
```

Al terminar:

```bash
scripts/instancias_locales.sh detener
```

`correr.sh` carga la configuración y ejecuta `run_all.sql`. Ese script borra y recrea las bases, crea las tablas, carga datos, crea roles, arma las vistas y corre las pruebas. Se puede ejecutar varias veces.

No conviene correr directamente:

```bash
psql -f run_all.sql
```

porque sin el `.env` el script no sabe a qué instancias conectarse.

## 3. Qué se crea

El proyecto tiene una instancia PostgreSQL por microservicio:

| Instancia local | Base | Contenido |
| --- | --- | --- |
| `localhost:5441` | `andina_catalogo` | sedes, almacenes, productos, proveedores, clientes |
| `localhost:5442` | `andina_identidad` | empleados, usuarios, auditoría |
| `localhost:5443` | `andina_compras` | órdenes y recepciones |
| `localhost:5444` | `andina_inventarios` | inventario por sede y transferencias |
| `localhost:5445` | `andina_ventas` | pedidos por sede, pagos y devoluciones |
| `localhost:5446` | `andina_reportes` | vistas materializadas con datos de las otras bases |

Cada base tiene un esquema con el nombre del servicio. Por ejemplo: `ventas.ped_bogota`.

## 4. ¿Por qué psql y no pgAdmin?

Porque el proyecto no trabaja una sola base, sino 6 instancias distintas. El script necesita cambiar de conexión, leer variables, incluir otros archivos y controlar errores. Esas cosas se hacen con comandos de psql.

pgAdmin no entiende esos comandos. Igual sirve para mirar el resultado:

- registrar `localhost` con los puertos `5441` a `5446`,
- entrar a la base que se quiera revisar,
- abrir el Query Tool,
- ejecutar consultas normales en SQL.

## 5. Usuarios de prueba

Contraseña de los usuarios de PostgreSQL de prueba: `Andina2026*`.

| Usuario | Rol | Alcance |
| --- | --- | --- |
| `admin_andina` | administrador | todas las instancias |
| `gerente_general` | gerencia | solo vistas de reportes |
| `inventario_bogota` | inventario | su fragmento de inventario |
| `compras_cedi` | compras | tablas de compras |
| `vendedor_bogota` | vendedor | pedidos, pagos y devoluciones de Bogotá |
| `auditor_interno` | auditor | lectura general, salvo contraseñas |

Ejemplo para probar permisos desde psql en la instancia de ventas:

```bash
psql "postgresql://vendedor_bogota:Andina2026*@localhost:5445/andina_ventas"
```

```sql
SET ROLE vendedor_bogota;
SELECT COUNT(*) FROM ventas.ped_bogota;   -- permitido
SELECT COUNT(*) FROM ventas.ped_cali;     -- error: permiso denegado
RESET ROLE;
```

Los usuarios de la aplicación son distintos: están en `identidad.usuarios` y entran por el gateway. Su clave sigue el formato `<usuario>2026`, por ejemplo `vendedor_cali` / `vendedor_cali2026`.

## 6. Backend

Con las bases encendidas y cargadas:

```bash
scripts/backend.sh iniciar
scripts/probar_backend.sh
scripts/backend.sh estado
scripts/backend.sh detener
```

Todo entra por el gateway:

```text
http://localhost:8080
```

También se puede levantar todo con Docker:

```bash
cp config/docker.env.example config/docker.env
docker compose up --build -d
scripts/probar_backend.sh
docker compose down
```

Las rutas, roles y servicios del backend están en `backend/README.md`.

## 7. Reportes

Los reportes son vistas materializadas, así que no se actualizan solas. Para refrescarlas:

```bash
scripts/correr.sh config/local.env reportes sql/05_reportes/refrescar.sql
```

Con el backend encendido, el servicio de reportes las refresca automáticamente cada `REFRESCO_MINUTOS`.

## 8. Problemas comunes

| Problema | Solución |
| --- | --- |
| `faltan las variables de conexion` | Usar `scripts/correr.sh config/local.env`, no `psql -f run_all.sql`. |
| `connection refused` | Las instancias están apagadas. Correr `scripts/instancias_locales.sh iniciar`. |
| `database is being accessed by other users` | Cerrar pgAdmin u otras ventanas de psql conectadas. |
| `relation ... does not exist` | Se está en la instancia equivocada. Cada tabla vive en la base de su servicio. |
| `dblink` no conecta | Revisar que la otra instancia esté encendida y que el `.env` tenga bien host, puerto y contraseña. |
| El backend dice `sin base de datos` | La instancia está apagada o la contraseña del `svc_*` no coincide. |
