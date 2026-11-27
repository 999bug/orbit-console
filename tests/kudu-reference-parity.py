import json
import os
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
import uuid
from http.cookiejar import CookieJar

BASE = os.environ.get("ORBIT_BASE_URL", "http://127.0.0.1:18080").rstrip("/")
REFERENCE = os.environ.get("KUDU_REFERENCE_URL", "http://172.20.78.176:8088").rstrip("/")
CLUSTER_ID = int(os.environ.get("ORBIT_CLUSTER_ID", "0") or "0")
WORKER_ID = int(os.environ.get("ORBIT_WORKER_ID", "0") or "0")
PASSWORD = os.environ.get("ORBIT_ADMIN_PASSWORD")
OPENER = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(CookieJar()))


def request(method, url, body=None, timeout=90):
    data = json.dumps(body, ensure_ascii=False).encode("utf-8") if body is not None else None
    headers = {"Content-Type": "application/json"} if data is not None else {}
    req = urllib.request.Request(url, data=data, headers=headers, method=method)
    try:
        with OPENER.open(req, timeout=timeout) as response:
            raw = response.read().decode("utf-8")
            return response.status, json.loads(raw) if raw else None
    except urllib.error.HTTPError as error:
        raw = error.read().decode("utf-8", errors="replace")
        try:
            payload = json.loads(raw)
        except json.JSONDecodeError:
            payload = raw
        if error.code not in (200, 201, 202):
            raise RuntimeError(f"{method} {url} -> {error.code}: {payload}")
        return error.code, payload


def orbit(operation, payload):
    _, job = request("POST", BASE + f"/api/workers/{WORKER_ID}/jobs", {
        "cluster_id": CLUSTER_ID,
        "operation": operation,
        "payload": payload,
        "idempotency_key": "parity-" + uuid.uuid4().hex,
    })
    deadline = time.time() + 180
    while time.time() < deadline:
        _, current = request("GET", BASE + f"/api/jobs/{job['id']}")
        if current.get("status") in ("success", "failed", "canceled"):
            if current["status"] != "success":
                raise RuntimeError(f"Orbit {operation} failed: {current}")
            value = current.get("result")
            return json.loads(value) if isinstance(value, str) else value
        time.sleep(0.25)
    raise RuntimeError(f"Orbit {operation} timed out")


def reference(method, path, body=None, params=None):
    if params:
        path += "?" + urllib.parse.urlencode(params)
    return request(method, REFERENCE + path, body)[1]


def check(name, condition, detail=None):
    if not condition:
        raise RuntimeError(f"FAIL {name}: {detail}")
    print("PASS", name, flush=True)


def table_map(listing):
    return {
        table["name"]: {
            "name": table["name"],
            "shortName": table.get("shortName"),
            "db": table.get("db"),
            "columnCount": table.get("columnCount"),
            "impalaManaged": table.get("impalaManaged", False),
        }
        for group in listing.get("dbs", [])
        for table in group.get("tables", [])
    }


def schema_signature(detail):
    return {
        "name": detail["name"],
        "tableId": detail.get("tableId"),
        "numReplicas": detail.get("numReplicas"),
        "impalaManaged": detail.get("impalaManaged", False),
        "systemTable": detail.get("systemTable", False),
        "statsSource": (detail.get("stats") or {}).get("source"),
        "primaryKey": detail["primaryKey"],
        "columns": [{
            "name": column["name"], "type": column["type"], "key": column["key"],
            "nullable": column["nullable"], "precision": column.get("precision"),
            "scale": column.get("scale"), "length": column.get("length"),
        } for column in detail["columns"]],
        "partition": detail.get("partition"),
    }


def query_signature(response):
    rows = sorted(response.get("rows", []), key=lambda row: json.dumps(row, sort_keys=True, ensure_ascii=False))
    return {
        "columns": [{key: column.get(key) for key in ("name", "type", "key", "nullable", "precision", "scale", "length")} for column in response.get("columns", [])],
        "rows": rows,
        "returned": response.get("returned"),
        "hasNext": response.get("hasNext"),
        "clientFiltered": response.get("clientFiltered"),
        "truncated": response.get("truncated"),
    }


def main():
    if not PASSWORD:
        raise RuntimeError("ORBIT_ADMIN_PASSWORD is required")
    if CLUSTER_ID <= 0 or WORKER_ID <= 0:
        raise RuntimeError("ORBIT_CLUSTER_ID and ORBIT_WORKER_ID are required")
    request("POST", BASE + "/api/auth/login", {"username": "admin", "password": PASSWORD})

    ref_list = reference("GET", "/api/tables")
    orbit_list = orbit("kudu.tables.list", {})
    ref_tables = table_map(ref_list)
    orbit_tables = table_map(orbit_list)
    check("table catalog count", ref_list.get("totalTables") == orbit_list.get("totalTables"), (ref_list.get("totalTables"), orbit_list.get("totalTables")))
    check("table catalog stats source", ref_list.get("statsSource") == orbit_list.get("statsSource"), (ref_list.get("statsSource"), orbit_list.get("statsSource")))
    check("table catalog names and groups", set(ref_tables) == set(orbit_tables), (len(ref_tables), len(orbit_tables), sorted(set(ref_tables) ^ set(orbit_tables))[:10]))
    mismatches = [name for name in ref_tables if ref_tables[name] != orbit_tables.get(name)]
    check("table catalog metadata", not mismatches, mismatches[:10])

    for table in ("bigdb.mixed_types", "itdb1.orders", "itdb1.users"):
        ref_detail = reference("GET", "/api/table", params={"table": table})
        orbit_detail = orbit("kudu.table.describe", {"table": table})
        check("schema and partition " + table, schema_signature(ref_detail) == schema_signature(orbit_detail), (schema_signature(ref_detail), schema_signature(orbit_detail)))

    queries = [
        ("orders page", "itdb1.orders", {"limit": 25, "offset": 0}),
        ("orders projection", "itdb1.orders", {"columns": ["order_id", "status"], "limit": 25, "offset": 0}),
        ("orders offset", "itdb1.orders", {"limit": 50, "offset": 100}),
        ("filter EQ", "itdb1.orders", {"filters": [{"column": "order_id", "op": "EQ", "value": 2}], "limit": 10}),
        ("filter IN", "itdb1.orders", {"filters": [{"column": "order_id", "op": "IN", "values": [2, 3, 4]}], "limit": 10}),
        ("filter LT", "itdb1.orders", {"filters": [{"column": "order_id", "op": "LT", "value": 10}], "limit": 10}),
        ("filter LTE", "itdb1.orders", {"filters": [{"column": "order_id", "op": "LTE", "value": 10}], "limit": 10}),
        ("filter GT", "itdb1.orders", {"filters": [{"column": "order_id", "op": "GT", "value": 1000}], "limit": 10}),
        ("filter GTE", "itdb1.orders", {"filters": [{"column": "order_id", "op": "GTE", "value": 1000}], "limit": 10}),
        ("filter PREFIX", "itdb1.orders", {"filters": [{"column": "customer", "op": "PREFIX", "value": "cust-1"}], "limit": 20}),
        ("filter NE", "itdb1.orders", {"filters": [{"column": "status", "op": "NE", "value": "SHIPPED"}], "limit": 20}),
        ("filter IS_NULL", "itdb1.orders", {"filters": [{"column": "customer", "op": "IS_NULL"}], "limit": 20}),
        ("filter IS_NOT_NULL", "itdb1.orders", {"filters": [{"column": "customer", "op": "IS_NOT_NULL"}], "limit": 20}),
        ("nullable numeric", "itdb1.users", {"filters": [{"column": "age", "op": "IS_NULL"}], "limit": 20}),
    ]
    for name, table, payload in queries:
        ref_query = reference("POST", "/api/table/query", {"table": table, **payload}, params={"table": table})
        orbit_query = orbit("kudu.table.query", {"table": table, **payload})
        check(name, query_signature(ref_query) == query_signature(orbit_query), (query_signature(ref_query), query_signature(orbit_query)))

    print("ALL REFERENCE PARITY CHECKS PASSED", flush=True)


if __name__ == "__main__":
    try:
        main()
    except Exception as error:
        print("PARITY FAILED:", error, file=sys.stderr, flush=True)
        raise
