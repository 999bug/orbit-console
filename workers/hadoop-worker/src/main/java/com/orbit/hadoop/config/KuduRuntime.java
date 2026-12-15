package com.orbit.hadoop.config;

import com.fasterxml.jackson.databind.ObjectMapper;
import com.orbit.hadoop.kudu.KuduConnectionManager;
import com.orbit.hadoop.kudu.KuduSessionTemplate;
import com.orbit.hadoop.model.ClusterConfig;
import com.orbit.hadoop.service.AutoTableService;
import com.orbit.hadoop.service.ClusterStatusService;
import com.orbit.hadoop.service.DdlService;
import com.orbit.hadoop.service.MasterWebUiClient;
import com.orbit.hadoop.service.MaintenanceService;
import com.orbit.hadoop.service.RowService;
import com.orbit.hadoop.service.TableCatalogService;
import com.orbit.hadoop.service.TableCompareService;
import com.orbit.hadoop.service.TableSchemaService;
import com.orbit.hadoop.service.TestActionService;

/**
 * 一次作业的集群运行时；所有连接与缓存都随作业结束释放。
 */
public class KuduRuntime implements AutoCloseable {

    private final ClusterConfig config;
    private final KuduConnectionManager connection;
    private final TableCatalogService catalog;
    private final TableSchemaService schema;
    private final RowService rows;
    private final DdlService ddl;
    private final ClusterStatusService status;
    private final KuduSessionTemplate sessionTemplate;
    private final MaintenanceService maintenance;
    private final TestActionService testActions;
    private final AutoTableService autoTables;
    private final TableCompareService compare;

    public KuduRuntime(ClusterConfig config, KuduProperties props, ObjectMapper mapper) {
        this.config = config;
        this.connection = new KuduConnectionManager(config.masters(),
                config.operationTimeout(props.getOperationTimeoutMs()),
                config.adminTimeout(props.getAdminTimeoutMs()),
                config.connectTimeout(props.getConnectTimeoutMs()),
                config.kerberos(), config.kerberosPrincipal(), config.kerberosKeytabPath(),
                config.kerberosKrb5ConfPath());
        MasterWebUiClient webUi = new MasterWebUiClient(config, connection, props, mapper);
        this.catalog = new TableCatalogService(connection, webUi);
        this.schema = new TableSchemaService(connection, catalog);
        this.sessionTemplate = new KuduSessionTemplate(connection, props);
        this.rows = new RowService(connection, sessionTemplate, props);
        this.ddl = new DdlService(connection);
        this.status = new ClusterStatusService(connection, webUi, config);
        this.maintenance = new MaintenanceService(connection, props);
        this.testActions = new TestActionService(connection, ddl, sessionTemplate, props);
        this.autoTables = new AutoTableService(connection, ddl, sessionTemplate);
        this.compare = new TableCompareService(props);
    }

    public KuduConnectionManager connection() {
        return connection;
    }

    public KuduConnectionManager.ProbeResult probe() {
        return connection.probe();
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

    public KuduSessionTemplate session() {
        return sessionTemplate;
    }

    public MaintenanceService maintenance() {
        return maintenance;
    }

    public TestActionService testActions() {
        return testActions;
    }

    public AutoTableService autoTables() {
        return autoTables;
    }

    public TableCompareService compare() {
        return compare;
    }

    @Override
    public void close() {
        connection.shutdown();
    }
}
