# Fragmentos por sede y vistas locales

Aquí están las copias para lectura de los fragmentos de **inventarios** y **pedidos de venta**, junto con las vistas locales de cada sede. Las vistas que juntan las cuatro sedes están en la carpeta hermana `vistas-unificadas/`.

## Qué hay aquí

- `inventarios.sql`: crea `inv_bogota`, `inv_medellin`, `inv_cali` e `inv_cedi`, las existencias por sede, almacén y producto.
- `ventas.sql`: crea los pedidos (`ped_*`) y su detalle (`det_ped_*`), y al final las vistas locales de pagos y devoluciones por sede.

## Cómo se reparten las filas

Cada fragmento lleva un `CHECK (id_sede = n)`: solo acepta filas de su sede, así una fila nunca queda en dos fragmentos. Cada sede numera sus pedidos desde 1, por eso la clave del pedido es `(id_sede, id_pedido)`. El detalle se parte igual que su pedido (fragmentación derivada) y se une con una FK compuesta `(id_sede, id_pedido)`.

Para ver el inventario o los pedidos de toda la empresa se juntan las cuatro tablas con `UNION ALL`. Esas vistas unificadas no están aquí: están en [`vistas-unificadas/vistas.sql`](../vistas-unificadas/vistas.sql).

## Vistas locales por sede

`pagos` y `devoluciones` no están fragmentados: son una tabla para las cuatro sedes. Para que el vendedor solo vea y registre lo suyo, `ventas.sql` crea una vista por sede (`pagos_bogota`, `devoluciones_bogota`, `detalle_devolucion_bogota`, y así con las demás). Son actualizables y tienen `WITH CHECK OPTION`: por la vista no se puede guardar un pago de otra sede ni de un pedido que no esté en el fragmento de esa sede.

La razón de conservar `id_sede` en estas tablas está explicada en la normalización del entregable 4, sección 4.1.
