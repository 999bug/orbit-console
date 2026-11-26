package com.orbit.hadoop.config;

import com.fasterxml.jackson.databind.ObjectMapper;
import com.orbit.hadoop.kudu.KuduConnectionManager;
import com.orbit.hadoop.kudu.KuduSessionTemplate;
import com.orbit.hadoop.model.ClusterConfig;
import com.orbit.hadoop.service.ClusterStatusService;
import com.orbit.hadoop.service.DdlService;
import com.orbit.hadoop.service.MasterWebUiClient;
import com.orbit.hadoop.service.RowService;
import com.orbit.hadoop.service.TableCatalogService;
import com.orbit.hadoop.service.TableSchemaService;

/**
 * 一次作业的集群运行时；所有连接与缓存都随作业结束释放。
 */
public class KuduRuntime implements AutoCloseable {

    private final ClusterConfig config;
    private final KuduProperties properties;
    private final KuduConnectionManager connection;
    private final TableCatalogService catalog;
    private final TableSchemaService schema;
    private final RowService rows;
    private final DdlService ddl;
    private final ClusterStatusService status;

    public KuduRuntime(ClusterConfig config, KuduProperties props, ObjectMapper mapper) {
        this.config = config;
        this.properties = props;
        this.connection = new KuduConnectionManager(config.masters(),
                config.operationTimeout(props.getOperationTimeoutMs()),
                config.adminTimeout(props.getAdminTimeoutMs()),
                config.connectTimeout(props.getConnectTimeoutMs()));
        MasterWebUiClient webUi = new MasterWebUiClient(config, connection, props, mapper);
        this.catalog = new TableCatalogService(connection, webUi);
        this.schema = new TableSchemaService(connection, catalog);
        KuduSessionTemplate session = new KuduSessionTemplate(connection, props);
        this.rows = new RowService(connection, session, props);
        this.ddl = new DdlService(connection);
        this.status = new ClusterStatusService(connection, webUi, config);
    }

    public KuduConnectionManager connection() {
        return connection;
    }

    public KuduConnectionManager.ProbeResult probe() {
        return KuduConnectionManager.probe(connection.masters(), connection.operationTimeoutMs(),
                config.adminTimeout(properties.getAdminTimeoutMs()),
                config.connectTimeout(properties.getConnectTimeoutMs()));
    }

    public TableCatalogService catalog() {
        return catalog;
    }

    public TableSchemaService schema() {
        return schema;
    }

    public RowService rows() {
        return rows;
    }

    public DdlService ddl() {
        return ddl;
    }

    public ClusterStatusService status() {
        return status;
    }

    @Override
    public void close() {
        connection.shutdown();
    }
}
