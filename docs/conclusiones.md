# Conclusiones y extensiones

Proyecto final de Bases de Datos · Comercializadora Andina S.A.S.

## 1. Cumplimiento de los requisitos

Los criterios de aceptación del enunciado (sección 18 de [`analisis.md`](analisis.md)), y dónde se
comprueba cada uno:

| Criterio | Cumple | Dónde se ve |
| --- | --- | --- |
| Problema y alcance documentados | ✓ | [`problema-alcance-supuestos-reglasdenegocio.md`](problema-alcance-supuestos-reglasdenegocio.md) |
| Modelo E-R con entidades y cardinalidades | ✓ | `diagramas/02_modelo_ER/` |
| Modelo relacional normalizado hasta 3FN | ✓ | `diagramas/03_modelo_relacional/` y [`normalizacion.md`](normalizacion.md) |
| Entidades asignadas a su módulo | ✓ | [`distribucion.md`](distribucion.md): cada tabla vive en la instancia de su servicio |
| Al menos 4 sedes y 4 almacenes | ✓ | 4 sedes y 5 almacenes (el CEDI tiene dos bodegas) |
| Catálogo, compras, inventarios, transferencias, ventas, pagos y devoluciones | ✓ | `sql/02_tablas/` |
| Claves y restricciones implementadas | ✓ | Pruebas 1 a 4c de la [`matriz`](matriz-pruebas.md) |
| Historial de precios de compras y ventas | ✓ | `costo_unitario` en el detalle de cada orden y `precio_unitario` en el de cada pedido: el precio queda fijo aunque cambie el de lista |
| Seis roles y sus privilegios | ✓ | `sql/06_roles/` y las 16 pruebas de permisos (9.x) |
| Esquemas de los módulos documentados | ✓ | [`distribucion.md`](distribucion.md) y [`diccionario-datos.md`](diccionario-datos.md) |
| Fragmentación horizontal de dos conjuntos por sede | ✓ | Inventarios (`inv_*`) y pedidos (`ped_*` + `det_ped_*`), con `CHECK (id_sede = n)` |
| Los fragmentos se pueden consultar solos | ✓ | Pruebas 5 y 5b; el backend lee solo el fragmento de la sede de la sesión |
| Vistas consolidadas que integran los fragmentos | ✓ | `vista_*_consolidado` con `UNION ALL`; prueba 6 (304 = 304) |
| Al menos 10 vistas, locales y consolidadas | ✓ | 13 vistas materializadas (consolidadas) en reportes + 12 vistas locales por sede en ventas (`pagos_<sede>`...) |
| Las 20 consultas | ✓ | `sql/07_consultas/` e [`analisis-resultados.md`](analisis-resultados.md) |
| Recursos SQL exigidos | ✓ | Tabla de cobertura en `sql/07_consultas/README.md`: 7 CTE, 5 consultas con funciones de ventana, `EXCEPT`, `INTERSECT`, `UNION ALL`, `NOT EXISTS`, subconsultas correlacionadas |
| Mínimos de volumen y periodo | ✓ | 80 productos, 100 clientes, 300 pedidos, 60 órdenes, 25 transferencias, 22 devoluciones, de mayo a octubre (6 meses) |
| Escenarios para resultados variados | ✓ | Ver la tabla de abajo |
| Pruebas de integridad, fragmentación, consultas y permisos | ✓ | [`matriz-pruebas.md`](matriz-pruebas.md): 40 de 40 |
| El reporte corporativo no duplica | ✓ | Prueba 10: cada total = el de la fuente; con un solo `JOIN` saldría 3,7 veces más |
| Resultados, evidencias, manual y conclusiones | ✓ | `evidencias*.txt`, [`manual-ejecucion.md`](manual-ejecucion.md) y este documento |

**Los 12 escenarios de negocio obligatorios** aparecen en los resultados:

| Escenario | Consulta que lo muestra |
| --- | --- |
| Existencias distintas por sede | 1, 18 |
| Productos sin ventas recientes | 16 (14 productos) |
| Clientes de varias sedes | 6 (63 clientes) |
| Proveedores con retrasos | 11 (dos nunca cumplen) |
| Pedidos con pagos parciales | 7 (61 pedidos con saldo) |
| Compras incompletas | 12 (13 órdenes parciales) |
| Transferencias en tránsito | 13 (4 transferencias) |
| Productos bajo el stock mínimo | 2 (48 alertas) |
| Diferencias entre enviado y recibido | 14 (4 transferencias) |
| Productos con devoluciones | 17 |
| Productos activos sin inventario en una sede | 3 (34 casos) |
| Vendedores con ventas distintas | 19 |

## 2. Lo que se hizo además del enunciado

El enunciado aceptaba una sola instancia con un esquema por módulo, y aclaraba (sección 7) que eso
es una **simulación académica** de los microservicios, no microservicios independientes. Este
proyecto **no es esa simulación**: son 6 instancias de PostgreSQL separadas, y se comprueba con
pruebas, no solo se afirma (9.2: gerencia ni existe en la instancia de ventas; 11.1 y 11.2: desde
ventas no se puede leer ni nombrar la base de catálogo). La comparación completa está en
[`distribucion.md`](distribucion.md#no-es-una-simulación-académica). Además se agregó lo que el
enunciado no pedía:

- **Una instancia de PostgreSQL por servicio**, no solo una base: en local, 6 servidores en
  puertos distintos; en la nube, 6 proyectos de Neon. Los mismos scripts sirven para los dos.
- **Backend en Go:** un programa por microservicio, cada uno conectado solo a su instancia con su
  usuario `svc_*`, y un gateway que valida la sesión y es la única entrada.
- **Un front** que muestra cada pantalla con el fragmento de donde salen los datos, permite
  registrar pagos, recepciones y movimientos de inventario, y muestra el estado de los servicios en vivo.
- **Docker:** todo el sistema (6 bases + backend) se levanta con un comando.
- **Desplegado:** las bases en Neon y el backend en una VM de Azure.

## 3. Limitaciones

Lo que el sistema **no** hace, o hace de forma simplificada, y por qué:

| Limitación | Consecuencia | Por qué se aceptó |
| --- | --- | --- |
| Reportes usa `dblink` | Reportes depende de cómo están hechas las tablas de los demás: si un servicio cambia una tabla, el refresco se rompe | Es la forma más simple de integrar con SQL, que es lo que evalúa la materia. Es la única excepción a "cada servicio solo ve lo suyo" (supuesto S-18) |
| `dblink` entra con el dueño de cada instancia | Tiene más permisos de los que necesita | Lo correcto sería un usuario de solo lectura por instancia; queda como mejora |
| Los reportes van atrasados | Hasta el siguiente refresco (5 minutos) no muestran lo último | Consistencia eventual, a propósito: los reportes no cargan a las bases del día a día (prueba 12) |
| No hay FK entre bases | La base no impide guardar un id de otra base que no existe | PostgreSQL no lo permite. Se revisa con la prueba extra (0 huérfanos) y en el backend, que valida con catálogo antes de guardar un pedido |
| No hay triggers | Que una recepción sume al inventario no pasa solo | Son dos bases distintas: un trigger no puede tocar la otra. Es trabajo del backend (supuesto S-10) |
| El front no edita datos maestros | Catálogo, clientes y proveedores se consultan, pero no se crean ni se modifican desde las pantallas | El alcance del front fueron los flujos operativos; el mantenimiento de maestros queda como siguiente paso |
| Sesiones y bloqueo de login en memoria | Si identidad se reinicia, todos vuelven a entrar | Con una sola copia de identidad es suficiente |
| Sin HTTPS | Entre el navegador y la VM el tráfico no va cifrado (de la VM a Neon sí) | Hace falta un dominio y un certificado; se puede agregar con Caddy |
| Todo el backend en una VM | Si la VM se apaga, se cae todo junto | Es disponibilidad, no arquitectura: cada servicio sigue siendo independiente |
| Latencia en la nube | Cada consulta va de Chile (VM) a Ohio (Neon): ~130 ms por viaje | La suscripción de estudiante solo permite algunas regiones |
| Reiniciar los datos borra todo | `correr.sh` hace `DROP DATABASE` | Para un proyecto con datos de prueba es lo más simple; en producción se usan migraciones |
| Datos de prueba sintéticos | Los análisis describen los datos generados, no una empresa real | Así lo permite el enunciado (13.3) |

## 4. Extensiones futuras

Ordenadas de más a menos útiles:

1. **Edición de datos maestros en el front:** crear y modificar productos, clientes y proveedores
   desde las pantallas, con las mismas validaciones y roles que ya usa el backend.
2. **Reportes sin `dblink`:** que cada servicio publique sus cambios (eventos) y reportes los
   guarde en sus propias tablas. Así reportes dejaría de depender de las tablas de los demás.
3. **Un usuario de solo lectura** en cada instancia, solo para reportes.
4. **HTTPS** con Caddy y un dominio, y `COOKIE_SEGURA=true`.
5. **Sesiones en una base o en Redis**, para poder tener más de una copia de identidad.
6. **Migraciones** (archivos numerados que solo agregan cambios) en vez de borrar y crear.
7. **`REFRESH ... CONCURRENTLY`**, para que los reportes se puedan leer mientras se refrescan
   (necesita un índice único en cada vista).
8. **Monitoreo:** métricas de cada servicio (cuánto tarda, cuántos errores) y alertas.

## 5. Lo que aprendí con el proyecto

Más que una lista de cosas que quedaron bien, este proyecto me dejó varias ideas que antes veía en teoría y ahora entiendo mejor.

**Aprendí que una base de datos no es solo "una tabla con datos".** Antes de escribir nada en SQL, tuve que pensar bien qué cosas existían en la empresa y cómo se relacionaban. El modelo E-R me sirvió para eso: ver que una sede tiene almacenes, que un pedido contiene productos, que una orden de compra puede llegar en varias recepciones y que un producto puede tener varios proveedores. Cuando ese modelo quedó claro, pasar a tablas fue mucho más fácil.

**También entendí por qué se normaliza.** Al principio uno quiere poner todo en una sola tabla para que sea más rápido, pero eso trae problemas: se repite información y después no sabes cuál es la correcta. Llegar hasta tercera forma normal me ayudó a separar mejor las cosas. Por ejemplo, el precio de un producto cambia, pero el precio al que se vendió en un pedido no debería cambiar. Por eso se guarda en el detalle del pedido. Lo mismo pasa con el costo en las compras.

**Aprendí a cuidar las claves y las restricciones.** Las llaves primarias y foráneas no son solo adornos: son las que evitan que entren datos raros o que quede información huérfana. Con los `CHECK` pasó algo parecido: no dejan que un producto tenga precio negativo, que una fila de inventario caiga en la sede equivocada o que un estado no válido se guarde. Al principio parece mucho detalle, pero al final es lo que hace que los datos se puedan creer.

**La fragmentación por sede fue una de las partes que más me enseñó.** Separar los inventarios y los pedidos por sede me obligó a pensar en quién es dueño de cada dato. No es lo mismo preguntar "cuánto hay en Bogotá" que "cuánto hay en toda la empresa". Tuve que aprender a consultar un fragmento solo cuando la operación es local, y a unir todos cuando se quiere un reporte general. También entendí que la fragmentación no es solo partir tablas: hay que cuidar que cada registro quede en su lugar y que la suma de las partes dé el total correcto.

**Lo de bases separadas me enseñó que no todo se resuelve con un `JOIN`.** Cuando cada servicio tiene su propia base, ya no puedes cruzar tablas como si estuvieran juntas. Eso obliga a pensar de otra manera: cada servicio responde por lo suyo, los identificadores compartidos ayudan a mantener la relación entre servicios, y los reportes se arman trayendo la información de cada parte. Me costó entender que esa diferencia es justo el precio de tener servicios independientes.

**Aprendí que un reporte debe sumar, no mezclar.** Hay cosas que parecen sencillas, como juntar ventas, compras y transferencias, pero si se unen mal los números se multiplican. Me pasó con el reporte corporativo: una sola unión hacía que las ventas salieran casi cuatro veces más grandes. Tocar cada fuente por separado, resumirla y después unir los resultados fue la forma correcta. Esa fue una de las lecciones más claras de SQL.

**También me di cuenta de que los permisos son parte del diseño.** No basta con que la aplicación esconda botones o pantallas. Si el usuario de una sede no debe ver otra sede, lo mejor es que la base tampoco se lo permita. Ahí entendí para qué sirven los roles: gerencia solo consulta, ventas escribe lo de ventas, inventarios lo suyo, y así cada persona queda dentro de lo que le corresponde.

**Los datos de prueba también enseñan.** Con datos bien armados se notan cosas que en el enunciado no se ven: qué sede tiene más quiebres de stock, qué proveedores siempre llegan tarde, qué pedidos tienen saldo pendiente o qué productos se mueven entre sedes. Las consultas dejaron de ser solo ejercicios de SQL y empezaron a contar una historia del negocio.

**Después apareció la parte de Go, Docker y la nube.** Esa parte no es del centro del curso, pero me ayudó a ver cómo una base de datos se usa de verdad. Go sirvió para que cada servicio tuviera su propio programa y pudiera pedirle datos a otro servicio. Docker sirvió para levantar todo junto sin estar configurando cada cosa a mano. Y desplegar en Neon y Azure me mostró que una base local y una base en la nube se parecen, pero no son iguales: hay que pensar en conexiones, permisos, latencia y en qué pasa si algo se reinicia.

**Al final, lo que más me llevo es que una base de datos bien hecha no es la que tiene más tablas ni la consulta más difícil, sino la que organiza bien la información, cuida las reglas del negocio y responde preguntas útiles sin inventar datos ni duplicarlos.** Este proyecto me sirvió para entender eso en el curso y también para probar cómo se ve ese mismo trabajo cuando se sale de la máquina local y se arma como un sistema más grande.
