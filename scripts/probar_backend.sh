#!/usr/bin/env bash
# probar_backend.sh
# prueba el backend de punta a punta, como lo haria un navegador: todo
# pasa por el gateway. sirve igual en local y en docker.
#
#   scripts/probar_backend.sh [http://localhost:8080]
#
# las claves de prueba son <usuario>2026 (ver sql/04_datos/identidad.sql).
# ojo: crea un pedido de prueba en la sede de cali.

set -uo pipefail
G="${1:-http://localhost:8080}"
TMP="$(mktemp -d)"; trap 'rm -rf "$TMP"' EXIT
OK=0; FALLAS=0

# revisar "descripcion" codigo_esperado curl...
revisar() {
    local desc="$1" esperado="$2"; shift 2
    local codigo
    codigo=$(curl -s -o "$TMP/cuerpo" -w '%{http_code}' "$@")
    if [ "$codigo" = "$esperado" ]; then
        OK=$((OK + 1)); printf '  ok     %-55s %s\n' "$desc" "$codigo"
    else
        FALLAS=$((FALLAS + 1)); printf '  FALLA  %-55s %s (se esperaba %s): %s\n' "$desc" "$codigo" "$esperado" "$(head -c 150 "$TMP/cuerpo")"
    fi
}
login() { curl -s -c "$TMP/$1" -o /dev/null -X POST "$G/api/identidad/login" -d "{\"usuario\":\"$1\",\"password\":\"${1}2026\"}"; }
como() { local u="$1"; shift; revisar "$1" "$2" -b "$TMP/$u" "${@:3}"; }

echo "== gateway en $G"
# esperar a que los seis servicios esten listos (hasta 60 s): recien
# arrancados, o con neon despertando una base dormida, tardan unos segundos
for i in $(seq 1 30); do
    [ "$(curl -s -o /dev/null -w '%{http_code}' "$G/salud")" = "200" ] && break
    [ "$i" = 1 ] && echo "  (esperando a que todos los servicios esten listos...)"
    sleep 2
done
revisar "los seis servicios responden (/salud)"            200 "$G/salud"

echo "== login y sesion"
revisar "sin sesion no se entra"                            401 "$G/api/catalogo/productos"
revisar "clave mala"                                        401 -X POST "$G/api/identidad/login" -d '{"usuario":"vendedor_cali","password":"x"}'
revisar "login bien"                                        200 -X POST "$G/api/identidad/login" -d '{"usuario":"vendedor_cali","password":"vendedor_cali2026"}'
# 5 claves malas seguidas bloquean a ese usuario 15 min (con un usuario que
# no existe, para no dejar bloqueada ninguna cuenta de verdad)
for i in 1 2 3 4 5; do curl -s -o /dev/null -X POST "$G/api/identidad/login" -d '{"usuario":"no_existe","password":"x"}'; done
revisar "5 claves malas: el usuario queda bloqueado"         429 -X POST "$G/api/identidad/login" -d '{"usuario":"no_existe","password":"x"}'
for u in admin_andina gerente_general inventario_cali compras_cedi vendedor_cali vendedor_bogota auditor_interno; do login "$u"; done
como vendedor_cali "quien soy"                              200 "$G/api/identidad/yo"
como vendedor_cali "un header falso no da permisos"         403 -H 'X-Usuario-Rol: ADMINISTRADOR' "$G/api/identidad/auditoria"
como auditor_interno "el auditor ve la auditoria"           200 "$G/api/identidad/auditoria"

echo "== cada rol ve lo suyo"
como vendedor_cali   "vendedor: productos"                  200 "$G/api/catalogo/productos"
como vendedor_cali   "vendedor: pedidos de su sede"         200 "$G/api/ventas/pedidos"
como vendedor_cali   "vendedor: no ve compras"              403 "$G/api/compras/ordenes"
como vendedor_cali   "vendedor: no ve reportes"             403 "$G/api/reportes"
como inventario_cali "inventario: su fragmento"             200 "$G/api/inventarios/mi-sede"
como inventario_cali "inventario: alertas"                  200 "$G/api/reportes/vista_alertas_reabastecimiento"
como inventario_cali "inventario: no ve el corporativo"     403 "$G/api/reportes/vista_reporte_corporativo"
como compras_cedi    "compras: ordenes"                     200 "$G/api/compras/ordenes"
como compras_cedi    "compras: detalle de una orden"        200 "$G/api/compras/ordenes/1"
como gerente_general "gerencia: reporte corporativo"        200 "$G/api/reportes/vista_reporte_corporativo"
como gerente_general "gerencia: vista que no existe"        404 "$G/api/reportes/pg_shadow"
como gerente_general "gerencia: no puede refrescar"         403 -X POST "$G/api/reportes/refrescar"

echo "== crear un pedido (vendedor_cali)"
como vendedor_cali "pedido valido"                          201 -X POST "$G/api/ventas/pedidos" -d '{"id_cliente":5,"productos":[{"id_producto":1,"cantidad":3},{"id_producto":17,"cantidad":2}]}'
ID=$(python3 -c "import json; print(json.load(open('$TMP/cuerpo'))['pedido']['id_pedido'])" 2>/dev/null || echo 0)
como vendedor_cali "el pedido $ID se ve en su sede"         200 "$G/api/ventas/pedidos/$ID"
como vendedor_cali "producto descontinuado"                 400 -X POST "$G/api/ventas/pedidos" -d '{"id_cliente":5,"productos":[{"id_producto":39,"cantidad":1}]}'
como vendedor_cali "cliente que no existe"                  400 -X POST "$G/api/ventas/pedidos" -d '{"id_cliente":9999,"productos":[{"id_producto":1,"cantidad":1}]}'
como vendedor_cali "producto repetido"                      400 -X POST "$G/api/ventas/pedidos" -d '{"id_cliente":5,"productos":[{"id_producto":1,"cantidad":1},{"id_producto":1,"cantidad":1}]}'
como gerente_general "gerencia no crea pedidos"             403 -X POST "$G/api/ventas/pedidos" -d '{"id_cliente":5,"productos":[{"id_producto":1,"cantidad":1}]}'

echo "== escrituras de ventas: pagos y estado"
como vendedor_cali "pago con medio invalido"                400 -X POST "$G/api/ventas/pagos" -d "{\"id_pedido\":$ID,\"valor_centavos\":1000,\"medio_pago\":\"BITCOIN\"}"
como vendedor_cali "registrar un pago"                      201 -X POST "$G/api/ventas/pagos" -d "{\"id_pedido\":$ID,\"valor_centavos\":5000,\"medio_pago\":\"EFECTIVO\"}"
como vendedor_cali "los pagos y el saldo se ven"            200 "$G/api/ventas/pedidos/$ID/pagos"
como vendedor_cali "un pago no puede superar el saldo"      409 -X POST "$G/api/ventas/pagos" -d "{\"id_pedido\":$ID,\"valor_centavos\":999999999,\"medio_pago\":\"EFECTIVO\"}"
como vendedor_cali "estado que no existe"                   400 -X POST "$G/api/ventas/pedidos/$ID/estado" -d '{"estado":"VOLANDO"}'
como vendedor_cali "confirmar el pedido"                    200 -X POST "$G/api/ventas/pedidos/$ID/estado" -d '{"estado":"CONFIRMADO"}'
como vendedor_cali "no se puede volver a PENDIENTE"         409 -X POST "$G/api/ventas/pedidos/$ID/estado" -d '{"estado":"PENDIENTE"}'
como vendedor_cali "entregar el pedido"                     200 -X POST "$G/api/ventas/pedidos/$ID/estado" -d '{"estado":"ENTREGADO"}'
como admin_andina  "un pedido entregado no se anula"        409 -X POST "$G/api/ventas/pedidos/$ID/estado" -d '{"estado":"ANULADO"}'

echo "== escrituras de compras: recepciones"
curl -s -b "$TMP/compras_cedi" "$G/api/compras/ordenes?estado=EMITIDA" > "$TMP/ordenes.json"
ORD=$(python3 -c "import json; d=json.load(open('$TMP/ordenes.json')); print(d['ordenes'][0]['id_orden_compra'] if d['ordenes'] else 0)" 2>/dev/null || echo 0)
if [ "$ORD" != "0" ]; then
    curl -s -b "$TMP/compras_cedi" "$G/api/compras/ordenes/$ORD" > "$TMP/orden.json"
    read -r PROD ALMACEN PEND <<<"$(python3 -c "
import json
d = json.load(open('$TMP/orden.json'))
l = next(x for x in d['lineas'] if x['cantidad_pendiente'] > 0)
print(l['id_producto'], d['orden']['id_almacen_destino'], l['cantidad_pendiente'])" 2>/dev/null)"
    antes=0
    for s in 1 2 3 4; do
        n=$(curl -s -b "$TMP/admin_andina" "$G/api/inventarios/mi-sede?sede=$s" |
            python3 -c "import json,sys; d=json.load(sys.stdin); print(sum(x['existencia_actual'] for x in d['existencias'] if x['id_producto']==$PROD and x['id_almacen']==$ALMACEN))" 2>/dev/null || echo 0)
        antes=$((antes + n))
    done
    como compras_cedi "no se recibe mas de lo pendiente"        400 -X POST "$G/api/compras/ordenes/$ORD/recepciones" -d "{\"lineas\":[{\"id_producto\":$PROD,\"cantidad_recibida\":$((PEND + 1))}]}"
    como compras_cedi "producto que no esta en la orden"        400 -X POST "$G/api/compras/ordenes/$ORD/recepciones" -d '{"lineas":[{"id_producto":99999,"cantidad_recibida":1}]}'
    como compras_cedi "recepcion de 1 unidad"                   201 -X POST "$G/api/compras/ordenes/$ORD/recepciones" -d "{\"lineas\":[{\"id_producto\":$PROD,\"cantidad_recibida\":1}]}"
    REC=$(python3 -c "import json; print(json.load(open('$TMP/cuerpo'))['recepcion']['id_recepcion'])" 2>/dev/null || echo 0)
    despues=0
    for s in 1 2 3 4; do
        n=$(curl -s -b "$TMP/admin_andina" "$G/api/inventarios/mi-sede?sede=$s" |
            python3 -c "import json,sys; d=json.load(sys.stdin); print(sum(x['existencia_actual'] for x in d['existencias'] if x['id_producto']==$PROD and x['id_almacen']==$ALMACEN))" 2>/dev/null || echo 0)
        despues=$((despues + n))
    done
    if [ "$despues" -eq "$((antes + 1))" ]; then
        OK=$((OK + 1)); echo "  ok     la recepcion sumo 1 al inventario ($antes -> $despues)"
    else
        FALLAS=$((FALLAS + 1)); echo "  FALLA  inventario del producto $PROD: $antes -> $despues (se esperaba $((antes + 1)))"
    fi
    como compras_cedi "reintentar el ingreso es idempotente"    200 -X POST "$G/api/compras/ordenes/$ORD/recepciones/$REC/inventario"
    como compras_cedi "y repetir el reintento tampoco suma"     200 -X POST "$G/api/compras/ordenes/$ORD/recepciones/$REC/inventario"
    tras=0
    for s in 1 2 3 4; do
        n=$(curl -s -b "$TMP/admin_andina" "$G/api/inventarios/mi-sede?sede=$s" |
            python3 -c "import json,sys; d=json.load(sys.stdin); print(sum(x['existencia_actual'] for x in d['existencias'] if x['id_producto']==$PROD and x['id_almacen']==$ALMACEN))" 2>/dev/null || echo 0)
        tras=$((tras + n))
    done
    if [ "$tras" -eq "$despues" ]; then
        OK=$((OK + 1)); echo "  ok     el reintento no duplico el stock ($tras)"
    else
        FALLAS=$((FALLAS + 1)); echo "  FALLA  el reintento duplico stock: $despues -> $tras"
    fi
else
    FALLAS=$((FALLAS + 1)); echo "  FALLA  no hay ordenes EMITIDA para probar la recepcion"
fi

echo "== escrituras de inventarios: transferencias"
curl -s -b "$TMP/admin_andina" "$G/api/inventarios/transferencias?estado=SOLICITADA" > "$TMP/transferencias.json"
TR=$(python3 -c "import json; d=json.load(open('$TMP/transferencias.json')); print(d['transferencias'][0]['id_transferencia'] if d['transferencias'] else 0)" 2>/dev/null || echo 0)
if [ "$TR" != "0" ]; then
    como inventario_cali "inventario no despacha de otra sede"  403 -X POST "$G/api/inventarios/transferencias/$TR/despachar"
    como admin_andina    "despachar la transferencia $TR"       200 -X POST "$G/api/inventarios/transferencias/$TR/despachar"
    como admin_andina    "no se despacha dos veces"             409 -X POST "$G/api/inventarios/transferencias/$TR/despachar"
    como admin_andina    "recibir con producto ajeno"           400 -X POST "$G/api/inventarios/transferencias/$TR/recibir" -d '{"lineas":[{"id_producto":99999,"cantidad_recibida":1}]}'
    como admin_andina    "recibir la transferencia"             200 -X POST "$G/api/inventarios/transferencias/$TR/recibir"
    como admin_andina    "no se recibe dos veces"               409 -X POST "$G/api/inventarios/transferencias/$TR/recibir"
else
    FALLAS=$((FALLAS + 1)); echo "  FALLA  no hay transferencias SOLICITADA para probar"
fi

echo "== reportes: consistencia eventual"
como admin_andina "refrescar ahora (admin)"                 200 -X POST "$G/api/reportes/refrescar"
como gerente_general "el pedido nuevo ya esta en reportes"  200 "$G/api/reportes/vista_pedidos_consolidado?sede=3&limite=5000"
if python3 -c "import json,sys; d=json.load(open('$TMP/cuerpo')); sys.exit(0 if any(r['id_pedido']==$ID for r in d['datos']) else 1)"; then
    OK=$((OK + 1)); echo "  ok     el pedido $ID aparece en vista_pedidos_consolidado"
else
    FALLAS=$((FALLAS + 1)); echo "  FALLA  el pedido $ID no aparece en vista_pedidos_consolidado"
fi

echo "== cerrar sesion"
como vendedor_cali "logout"                                 200 -X POST "$G/api/identidad/logout"
como vendedor_cali "despues del logout ya no entra"         401 "$G/api/identidad/yo"

echo
echo "resultado: $OK ok, $FALLAS fallas"
[ "$FALLAS" -eq 0 ]
