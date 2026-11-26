import { DeleteOutlined, PlusOutlined } from '@ant-design/icons';
import { Alert, App, Button, Col, Form, Input, InputNumber, Modal, Row, Select, Space, Switch, Typography } from 'antd';
import type { FormInstance } from 'antd';
import { useState } from 'react';
import type { KuduColumnDef, KuduCreateTableRequest } from '@/types';

const KUDU_TYPES = [
  'INT8', 'INT16', 'INT32', 'INT64', 'STRING', 'VARCHAR', 'BOOL', 'FLOAT', 'DOUBLE',
  'BINARY', 'DECIMAL', 'DATE', 'UNIXTIME_MICROS',
];

interface ColumnFormValue {
  name: string;
  type: string;
  key: boolean;
  nullable: boolean;
  precision?: number;
  scale?: number;
  length?: number;
  defaultValue?: string;
  comment?: string;
}

interface CreateTableFormValue {
  name: string;
  numReplicas: number;
  owner?: string;
  comment?: string;
  columns: ColumnFormValue[];
  hashColumns: string[];
  hashBuckets: number;
}

interface CreateTableModalProps {
  open: boolean;
  onClose: () => void;
  onSubmit: (request: KuduCreateTableRequest) => Promise<void>;
}

function TypeAttributes({ form, field }: { form: FormInstance<CreateTableFormValue>; field: { name: number } }) {
  const type = Form.useWatch(['columns', field.name, 'type'], form) ?? 'STRING';
  if (type === 'DECIMAL') {
    return (
      <Space>
        <Form.Item name={[field.name, 'precision']} label="Precision" rules={[{ required: true, message: '请输入精度' }]}>
          <InputNumber min={1} max={38} style={{ width: 110 }} />
        </Form.Item>
        <Form.Item name={[field.name, 'scale']} label="Scale" rules={[{ required: true, message: '请输入小数位' }]}>
          <InputNumber min={0} max={38} style={{ width: 100 }} />
        </Form.Item>
      </Space>
    );
  }
  if (type === 'VARCHAR') {
    return (
      <Form.Item name={[field.name, 'length']} label="Length" rules={[{ required: true, message: '请输入长度' }]}>
        <InputNumber min={1} style={{ width: 130 }} />
      </Form.Item>
    );
  }
  return <Typography.Text type="secondary">该类型无需额外属性</Typography.Text>;
}

function CreateTableForm({ onClose, onSubmit }: Omit<CreateTableModalProps, 'open'>) {
  const [form] = Form.useForm<CreateTableFormValue>();
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string>();
  const { message } = App.useApp();
  const columns = Form.useWatch('columns', form) ?? [];

  const submit = async (values: CreateTableFormValue) => {
    setError(undefined);
    setSaving(true);
    try {
      const names = values.columns.map((column) => column.name.trim());
      if (names.some((name) => !name)) {
        setError('列名不能为空');
        return;
      }
      if (new Set(names).size !== names.length) {
        setError('列名不能重复');
        return;
      }
      if (!values.columns.some((column) => column.key)) {
        setError('至少需要一个主键列');
        return;
      }
      if (/\s/.test(values.name.trim())) {
        setError('完整表名不能包含空格');
        return;
      }
      for (const column of values.columns) {
        if (!column.key && !column.nullable && !column.defaultValue?.trim()) {
          setError(`非空列 ${column.name} 必须填写默认值`);
          return;
        }
        if (column.type === 'DECIMAL' && (column.scale ?? 0) > (column.precision ?? 0)) {
          setError(`列 ${column.name} 的 scale 不能大于 precision`);
          return;
        }
      }
      const primaryKey = values.columns.filter((column) => column.key).map((column) => column.name.trim());
      if (values.hashColumns.some((name) => !primaryKey.includes(name))) {
        setError('Hash 分区列必须来自主键列');
        return;
      }

      const ordered = [...values.columns.filter((column) => column.key), ...values.columns.filter((column) => !column.key)];
      const request: KuduCreateTableRequest = {
        name: values.name.trim(),
        numReplicas: values.numReplicas,
        owner: values.owner?.trim() || undefined,
        comment: values.comment?.trim() || undefined,
        columns: ordered.map((column): KuduColumnDef => ({
          name: column.name.trim(),
          type: column.type,
          key: column.key,
          nullable: column.key ? false : column.nullable,
          precision: column.type === 'DECIMAL' ? column.precision : null,
          scale: column.type === 'DECIMAL' ? column.scale : null,
          length: column.type === 'VARCHAR' ? column.length : null,
          defaultValue: column.defaultValue?.trim() || null,
          comment: column.comment?.trim() || null,
        })),
        hashPartitions: values.hashColumns.length
          ? [{ columns: values.hashColumns, buckets: values.hashBuckets, seed: 0 }]
          : [],
        rangePartitionColumns: [],
        rangePartitions: [],
      };
      await onSubmit(request);
    } catch (reason) {
      const text = reason instanceof Error ? reason.message : '建表任务执行失败';
      setError(text);
      message.error(text);
    } finally {
      setSaving(false);
    }
  };

  return (
    <>
      {error && <Alert className="section-gap-small" type="error" showIcon message={error} />}
      <Form
        id="kudu-create-table-form"
        form={form}
        layout="vertical"
        initialValues={{
          name: '',
          numReplicas: 1,
          columns: [{ name: 'id', type: 'INT32', key: true, nullable: false }],
          hashColumns: [],
          hashBuckets: 4,
        }}
        onFinish={submit}
        requiredMark="optional"
      >
        <Row gutter={16}>
          <Col xs={24} md={12}>
            <Form.Item name="name" label="完整表名" rules={[{ required: true, whitespace: true, message: '请输入完整表名' }]} extra="Kudu 没有库概念，可使用 db.table 作为表名前缀。">
              <Input className="mono" placeholder="default.orders" autoFocus />
            </Form.Item>
          </Col>
          <Col xs={24} md={6}>
            <Form.Item name="numReplicas" label="副本数" rules={[{ required: true, message: '请选择副本数' }]}>
              <Select options={[1, 3, 5, 7].map((value) => ({ value, label: String(value) }))} />
            </Form.Item>
          </Col>
          <Col xs={24} md={6}>
            <Form.Item name="owner" label="Owner">
              <Input placeholder="可选" />
            </Form.Item>
          </Col>
        </Row>
        <Form.Item name="comment" label="表注释">
          <Input placeholder="可选" />
        </Form.Item>

        <div className="form-section-title form-section-title--with-action">
          <span>列定义</span>
          <Button icon={<PlusOutlined />} onClick={() => form.setFieldsValue({ columns: [...(form.getFieldValue('columns') ?? []), { name: '', type: 'STRING', key: false, nullable: true }] })}>添加列</Button>
        </div>
        <Form.List name="columns" rules={[{ validator: async (_, fields) => { if (!fields?.length) throw new Error('至少定义一列'); } }]}>
          {(fields, { remove }) => (
            <Space direction="vertical" size="middle" className="full-width">
              {fields.map((field) => (
                <div key={field.key} className="kudu-column-editor">
                  <Row gutter={12}>
                    <Col xs={24} md={8}>
                      <Form.Item name={[field.name, 'name']} label="列名" rules={[{ required: true, whitespace: true, message: '请输入列名' }]}>
                        <Input className="mono" placeholder="column_name" />
                      </Form.Item>
                    </Col>
                    <Col xs={24} md={7}>
                      <Form.Item name={[field.name, 'type']} label="类型" rules={[{ required: true }]}>
                        <Select options={KUDU_TYPES.map((value) => ({ value }))} />
                      </Form.Item>
                    </Col>
                    <Col xs={12} md={4}>
                      <Form.Item name={[field.name, 'key']} label="主键" valuePropName="checked">
                        <Switch size="small" />
                      </Form.Item>
                    </Col>
                    <Col xs={12} md={5}>
                      <Form.Item name={[field.name, 'nullable']} label="允许 NULL" valuePropName="checked">
                        <Switch size="small" />
                      </Form.Item>
                    </Col>
                  </Row>
                  <Row gutter={12} align="bottom">
                    <Col xs={24} md={8}><TypeAttributes form={form} field={field} /></Col>
                    <Col xs={24} md={8}>
                      <Form.Item name={[field.name, 'defaultValue']} label="默认值" extra="按字符串提交，由 Worker 按列类型解析。">
                        <Input placeholder="可选；非空列必填" />
                      </Form.Item>
                    </Col>
                    <Col xs={24} md={8}>
                      <Form.Item name={[field.name, 'comment']} label="列注释">
                        <Input placeholder="可选" />
                      </Form.Item>
                      <Button type="text" danger icon={<DeleteOutlined />} disabled={fields.length <= 1} onClick={() => remove(field.name)}>删除列</Button>
                    </Col>
                  </Row>
                </div>
              ))}
            </Space>
          )}
        </Form.List>

        <div className="form-section-title">基础分区</div>
        <Row gutter={16}>
          <Col xs={24} md={12}>
            <Form.Item name="hashColumns" label="Hash 分区列" extra="可选；只能选择主键列。不配置时由服务端使用默认分区。">
              <Select
                mode="multiple"
                allowClear
                placeholder="选择主键列"
                options={columns.filter((column) => column?.key).map((column) => ({ value: column.name, label: column.name }))}
              />
            </Form.Item>
          </Col>
          <Col xs={24} md={6}>
            <Form.Item name="hashBuckets" label="Hash 桶数" rules={[{ required: true, message: '请输入桶数' }]}>
              <InputNumber min={1} precision={0} style={{ width: '100%' }} />
            </Form.Item>
          </Col>
        </Row>
        <Alert type="info" showIcon message="基础建表支持列定义与单个 Hash 分区；Range 分区和高级编码/压缩配置请使用 Kudu 原生工具。" />
        <div className="modal-actions">
          <Button onClick={onClose} disabled={saving}>取消</Button>
          <Button type="primary" htmlType="submit" loading={saving}>提交建表任务</Button>
        </div>
      </Form>
    </>
  );
}

export function CreateTableModal({ open, onClose, onSubmit }: CreateTableModalProps) {
  return (
    <Modal title="新建 Kudu 表" open={open} onCancel={onClose} footer={null} width={980} destroyOnHidden>
      {open && <CreateTableForm onClose={onClose} onSubmit={onSubmit} />}
    </Modal>
  );
}
