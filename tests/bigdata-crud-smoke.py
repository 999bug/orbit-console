#!/usr/bin/env python3
"""HDFS / Hive / HBase 真实集群 CRUD 与连接验收脚本。

通过控制面 API 与已注册的对应平台 Worker 执行测试；不直接连接集群。
用法示例：
  ORBIT_BASE_URL=http://127.0.0.1:18080 \
  ORBIT_ADMIN_PASSWORD='<隔离测试实例密码>' \
  ORBIT_CLUSTER_TYPE=hdfs ORBIT_PLATFORM=apache \
  ORBIT_HDFS_DEFAULT_FS='hdfs://<namenode>:8020' \
  ORBIT_HDFS_CONFIG_PATH='/etc/hadoop/conf' \
  python tests/bigdata-crud-smoke.py
"""
import base64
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
ADMIN_PASSWORD = os.environ.get("ORBIT_ADMIN_PASSWORD")
CLUSTER_TYPE = os.environ.get("ORBIT_CLUSTER_TYPE", "hdfs").lower()
PLATFORM = os.environ.get("ORBIT_PLATFORM", "apache").lower()
WORKER_ID = int(os.environ.get("ORBIT_WORKER_ID", "0") or "0")
SUFFIX = time.strftime("%Y%m%d%H%M%S") + "_" + uuid.uuid4().hex[:6]
OPENER = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(CookieJar()))
CREATED_CLUSTER_ID = None


def call(method, path, body=None, expected=(200,), timeout=60):
    data = None
    headers = {}
    if body is not None:
        data = json.dumps(body, ensure_ascii=False).encode("utf-8")
        headers["Content-Type"] = "application/json"
    request = urllib.request.Request(BASE + path, data=data, headers=headers, method=method)
    try:
        with OPENER.open(request, timeout=timeout) as response:
            raw = response.read().decode("utf-8")
            return response.status, json.loads(raw) if raw else None
    except urllib.error.HTTPError as error:
        raw = error.read().decode("utf-8", errors="replace")
        try:
            payload = json.loads(raw)
        except json.JSONDecodeError:
            payload = raw
        if error.code not in expected:
            raise RuntimeError(f"{method} {path} -> {error.code}: {payload}")
        return error.code, payload


def check(name, condition, detail=None):
    if not condition:
        raise RuntimeError(f"FAIL {name}: {detail}")
    print("PASS", name, flush=True)


def env(name, default=""):
    return os.environ.get(name, default)


def common_kerberos():
    config = {"kerberos_enabled": env("ORBIT_KERBEROS_ENABLED", "false").lower() == "true"}
    if config["kerberos_enabled"]:
        config["kerberos_principal"] = env("ORBIT_KERBEROS_PRINCIPAL")
        config["kerberos_keytab_path"] = env("ORBIT_KERBEROS_KEYTAB_PATH")
        if env("ORBIT_KERBEROS_KRB5_CONF_PATH"):
            config["kerberos_krb5_conf_path"] = env("ORBIT_KERBEROS_KRB5_CONF_PATH")
    return config


def cluster_config():
    config = {"platform": PLATFORM}
    config.update(common_kerberos())
    if CLUSTER_TYPE == "hdfs":
        if env("ORBIT_HDFS_DEFAULT_FS"):
            config["default_fs"] = env("ORBIT_HDFS_DEFAULT_FS")
        if env("ORBIT_HDFS_CONFIG_PATH"):
            config["config_path"] = env("ORBIT_HDFS_CONFIG_PATH")
        if env("ORBIT_HDFS_USERNAME"):
            config["username"] = env("ORBIT_HDFS_USERNAME")
        config["allowed_paths"] = [env("ORBIT_HDFS_ALLOWED_PATH", "/orbit_smoke")]
    elif CLUSTER_TYPE == "hive":
        if env("ORBIT_HIVE_CONFIG_PATH"):
            config["config_path"] = env("ORBIT_HIVE_CONFIG_PATH")
        config["ha"] = env("ORBIT_HIVE_HA", "false").lower() == "true"
        if config["ha"]:
            if env("ORBIT_HIVE_ZK_QUORUM"):
                config["zk_quorum"] = env("ORBIT_HIVE_ZK_QUORUM")
            if env("ORBIT_HIVE_ZK_PORT"):
                config["zk_port"] = int(env("ORBIT_HIVE_ZK_PORT"))
            config["zk_namespace"] = env("ORBIT_HIVE_ZK_NAMESPACE", "hiveserver2")
        else:
            config["address"] = env("ORBIT_HIVE_ADDRESS", "127.0.0.1")
            config["port"] = int(env("ORBIT_HIVE_PORT", "10000"))
        if env("ORBIT_HIVE_USERNAME"):
            config["username"] = env("ORBIT_HIVE_USERNAME")
        if env("ORBIT_HIVE_PASSWORD"):
            config["password"] = env("ORBIT_HIVE_PASSWORD")
        if env("ORBIT_HIVE_SERVER_PRINCIPAL"):
            config["hive_server_principal"] = env("ORBIT_HIVE_SERVER_PRINCIPAL")
        if env("ORBIT_HIVE_SASL_QOP"):
            config["sasl_qop"] = env("ORBIT_HIVE_SASL_QOP")
        if env("ORBIT_HIVE_ZK_SERVER_PRINCIPAL"):
            config["zookeeper_server_principal"] = env("ORBIT_HIVE_ZK_SERVER_PRINCIPAL")
        config["allowed_database_prefixes"] = [env("ORBIT_HIVE_ALLOWED_DB_PREFIX", "orbit_smoke")]
    elif CLUSTER_TYPE == "hbase":
        if env("ORBIT_HBASE_CONFIG_DIR"):
            config["config_dir"] = env("ORBIT_HBASE_CONFIG_DIR")
        if env("ORBIT_HBASE_ZK_QUORUM"):
            config["zookeeper_quorum"] = env("ORBIT_HBASE_ZK_QUORUM")
        if env("ORBIT_HBASE_ZK_PORT"):
            config["zookeeper_port"] = int(env("ORBIT_HBASE_ZK_PORT"))
        if env("ORBIT_HBASE_ZNODE_PARENT"):
            config["znode_parent"] = env("ORBIT_HBASE_ZNODE_PARENT")
        if env("ORBIT_HBASE_ZK_SERVER_PRINCIPAL"):
            config["zookeeper_server_principal"] = env("ORBIT_HBASE_ZK_SERVER_PRINCIPAL")
        config["allowed_namespaces"] = [env("ORBIT_HBASE_ALLOWED_NS", "orbit_smoke")]
    else:
        raise RuntimeError(f"unsupported ORBIT_CLUSTER_TYPE: {CLUSTER_TYPE}")
    return config


def wait_job(job, timeout=180):
    deadline = time.time() + timeout
    current = job
    while time.time() < deadline:
        state = str(current.get("status", "")).lower()
        if state == "success":
            return current.get("result")
        if state in ("failed", "canceled"):
            raise RuntimeError(f"job {current.get('id')} {state}: {current.get('error')} result={current.get('result')}")
        time.sleep(0.5)
        _, current = call("GET", f"/api/jobs/{job['id']}")
    raise RuntimeError(f"job {job.get('id')} timed out")


def select_worker():
    if WORKER_ID:
        _, worker = call("GET", f"/api/workers/{WORKER_ID}")
        return worker
    _, workers = call("GET", "/api/workers")
    for worker in workers:
        if str(worker.get("status", "")).lower() != "online":
            continue
        capabilities = [str(item).lower() for item in worker.get("capabilities", [])]
        if CLUSTER_TYPE not in capabilities:
            continue
        if CLUSTER_TYPE != "kudu" and str(worker.get("platform", "")).lower() != PLATFORM:
            continue
        return worker
    raise RuntimeError(f"no online {CLUSTER_TYPE} worker for platform {PLATFORM}")


def run_job(worker_id, cluster_id, operation, payload):
    _, job = call("POST", f"/api/workers/{worker_id}/jobs", {
        "cluster_id": cluster_id,
        "operation": operation,
        "payload": payload,
        "idempotency_key": f"smoke-{SUFFIX}-{operation}",
    })
    return wait_job(job)


def smoke_hdfs(worker_id, cluster_id):
    root = env("ORBIT_HDFS_ALLOWED_PATH", "/orbit_smoke").rstrip("/") + f"/smoke_{SUFFIX}"
    file_path = root + "/hello.txt"
    renamed = root + "/renamed.txt"
    b64 = base64.b64encode(b"orbit-hdfs-smoke\n").decode()
    run_job(worker_id, cluster_id, "hdfs.fs.mkdir", {"path": root})
    run_job(worker_id, cluster_id, "hdfs.fs.write", {"path": file_path, "content_base64": b64, "overwrite": False, "confirm": file_path})
    read = run_job(worker_id, cluster_id, "hdfs.fs.read", {"path": file_path})
    check("hdfs read content", base64.b64decode(read["content_base64"]) == b"orbit-hdfs-smoke\n", read)
    listing = run_job(worker_id, cluster_id, "hdfs.fs.list", {"path": root})
    check("hdfs list", any(item["name"] == "hello.txt" for item in listing["entries"]), listing)
    run_job(worker_id, cluster_id, "hdfs.fs.rename", {"path": file_path, "destination": renamed, "confirm": file_path})
    run_job(worker_id, cluster_id, "hdfs.fs.write", {"path": renamed, "content_base64": base64.b64encode(b"more").decode(), "append": True, "confirm": renamed})
    read = run_job(worker_id, cluster_id, "hdfs.fs.read", {"path": renamed})
    check("hdfs append", base64.b64decode(read["content_base64"]) == b"orbit-hdfs-smoke\nmore", read)
    run_job(worker_id, cluster_id, "hdfs.fs.delete", {"path": renamed, "recursive": False, "confirm": renamed})
    run_job(worker_id, cluster_id, "hdfs.fs.delete", {"path": root, "recursive": True, "confirm": root})
    print("PASS hdfs CRUD smoke", flush=True)


def smoke_hive(worker_id, cluster_id):
    database = f"orbit_smoke_{SUFFIX}"
    table = "smoke_tbl"
    full = f"{database}.{table}"
    try:
        run_job(worker_id, cluster_id, "hive.database.create", {"database": database, "if_not_exists": False})
        run_job(worker_id, cluster_id, "hive.table.create", {
            "database": database,
            "table": table,
            "columns": [{"name": "id", "type": "bigint"}, {"name": "name", "type": "string"}],
            "partition_columns": [{"name": "dt", "type": "string"}],
            "if_not_exists": False,
        })
        describe = run_job(worker_id, cluster_id, "hive.table.describe", {"database": database, "table": table})
        check("hive describe columns", len(describe.get("columns", [])) >= 2, describe)
        run_job(worker_id, cluster_id, "hive.rows.insert", {
            "database": database, "table": table,
            "rows": [{"id": 1, "name": "alpha"}, {"id": 2, "name": "beta"}],
            "partition": {"dt": "2026-01-01"},
            "confirm": full,
        })
        query = run_job(worker_id, cluster_id, "hive.table.query", {"database": database, "table": table, "limit": 10, "offset": 0})
        check("hive query rows", query.get("row_count", 0) >= 2, query)
        run_job(worker_id, cluster_id, "hive.partition.add", {"database": database, "table": table, "partition": {"dt": "2026-01-02"}})
        partitions = run_job(worker_id, cluster_id, "hive.partitions.list", {"database": database, "table": table})
        check("hive partitions", len(partitions.get("partitions", [])) >= 2, partitions)
        run_job(worker_id, cluster_id, "hive.partition.drop", {"database": database, "table": table, "partition": {"dt": "2026-01-02"}, "confirm": full})
        run_job(worker_id, cluster_id, "hive.table.truncate", {"database": database, "table": table, "confirm": full})
    finally:
        try:
            run_job(worker_id, cluster_id, "hive.table.drop", {"database": database, "table": table, "confirm": full})
        except RuntimeError as error:
            print("WARN hive cleanup table:", error, file=sys.stderr)
        try:
            run_job(worker_id, cluster_id, "hive.database.drop", {"database": database, "confirm": database})
        except RuntimeError as error:
            print("WARN hive cleanup database:", error, file=sys.stderr)
    print("PASS hive CRUD smoke", flush=True)


def smoke_hbase(worker_id, cluster_id):
    namespace = env("ORBIT_HBASE_ALLOWED_NS", "orbit_smoke")
    table = f"smoke_{SUFFIX}"
    full = f"{namespace}:{table}"
    try:
        if namespace != "default":
            try:
                run_job(worker_id, cluster_id, "hbase.namespace.create", {"namespace": namespace})
            except RuntimeError:
                pass
        run_job(worker_id, cluster_id, "hbase.table.create", {
            "namespace": namespace, "table": table,
            "column_families": [{"name": "cf", "max_versions": 1}],
        })
        describe = run_job(worker_id, cluster_id, "hbase.table.describe", {"namespace": namespace, "table": table})
        check("hbase describe", any(item["name"] == "cf" for item in describe.get("column_families", [])), describe)
        run_job(worker_id, cluster_id, "hbase.rows.put", {
            "namespace": namespace, "table": table,
            "rows": [{"row_key": "r1", "cells": [{"family": "cf", "qualifier": "v", "value": "hello"}]}],
            "confirm": full,
        })
        row = run_job(worker_id, cluster_id, "hbase.rows.get", {"namespace": namespace, "table": table, "row_key": "r1"})
        check("hbase get row", any(cell["value"] == "hello" for cell in row.get("cells", [])), row)
        scan = run_job(worker_id, cluster_id, "hbase.rows.scan", {"namespace": namespace, "table": table, "prefix": "r", "limit": 10})
        check("hbase scan", scan.get("count", 0) >= 1, scan)
        run_job(worker_id, cluster_id, "hbase.rows.delete", {"namespace": namespace, "table": table, "row_key": "r1", "confirm": full})
        run_job(worker_id, cluster_id, "hbase.table.truncate", {"namespace": namespace, "table": table, "confirm": full})
    finally:
        try:
            run_job(worker_id, cluster_id, "hbase.table.drop", {"namespace": namespace, "table": table, "confirm": full})
        except RuntimeError as error:
            print("WARN hbase cleanup table:", error, file=sys.stderr)
    print("PASS hbase CRUD smoke", flush=True)


def main():
    global CREATED_CLUSTER_ID
    if not ADMIN_PASSWORD:
        raise RuntimeError("ORBIT_ADMIN_PASSWORD is required")
    call("POST", "/api/auth/login", {"username": "admin", "password": ADMIN_PASSWORD})
    worker = select_worker()
    worker_id = int(worker["id"])
    name = f"smoke-{CLUSTER_TYPE}-{SUFFIX}"
    _, cluster = call("POST", "/api/clusters", {
        "name": name, "type": CLUSTER_TYPE, "enabled": True, "config": cluster_config(),
    })
    CREATED_CLUSTER_ID = int(cluster["id"])
    _, job = call("POST", f"/api/clusters/{CREATED_CLUSTER_ID}/test")
    probe = wait_job(job)
    check("cluster connection test", bool(probe and probe.get("ok")), probe)
    if CLUSTER_TYPE == "hdfs":
        smoke_hdfs(worker_id, CREATED_CLUSTER_ID)
    elif CLUSTER_TYPE == "hive":
        smoke_hive(worker_id, CREATED_CLUSTER_ID)
    elif CLUSTER_TYPE == "hbase":
        smoke_hbase(worker_id, CREATED_CLUSTER_ID)
    print(f"ALL PASS {CLUSTER_TYPE} platform={PLATFORM} worker={worker_id} cluster={CREATED_CLUSTER_ID}")


if __name__ == "__main__":
    try:
        main()
    finally:
        if CREATED_CLUSTER_ID:
            try:
                call("DELETE", f"/api/clusters/{CREATED_CLUSTER_ID}")
            except Exception as error:  # noqa: BLE001
                print(f"WARN cleanup cluster {CREATED_CLUSTER_ID}: {error}", file=sys.stderr)
