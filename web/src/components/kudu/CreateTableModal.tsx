import { DeleteOutlined, PlusOutlined } from '@ant-design/icons';
import {
  Alert, App, Button, Col, Form, Input, InputNumber, Modal, Row, Select, Space, Steps, Switch, Typography,
} from 'antd';
import type { FormInstance } from 'antd';
import { useMemo, useState } from 'react';
import { createTableDdl, KUDU_COMPRESSIONS, KUDU_ENCODINGS, KUDU_TYPES, planCreateTable } from '@/lib/kudu';
import type { KuduCreateColumnDraft } from '@/lib/kudu';
import type { KuduCreateTableRequest, KuduHashPartition } from '@/types';

interface RangeFormValue {
  lower: Record<string, string>;
  upper: Record<string, string>;
}

interface CreateTableFormValue {
  name: string;
  numReplicas: number;
  owner?: string;
  comment?: string;
  columns: KuduCreateColumnDraft[];
  hashPartitions: KuduHashPartition[];
  rangePartitionColumns: string[];
  rangePartitions: RangeFormValue[];
}

interface CreateTableModalProps {
  open: boolean;
  onClose: () => void;
  onSubmit: (request: KuduCreateTableRequest) => Promise<void>;
}

const STEPS = [
  { title: '基本信息与列', description: '表名、副本、列定义' },
  { title: '分区配置', description: 'Hash 与 Range' },
  { title: '预览提交', description: '核对 DDL 与请求' },
];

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

function emptyRange(columns: string[]): RangeFormValue {
  return {
    lower: Object.fromEntries(columns.map((column) => [column, ''])),
    upper: Object.fromEntries(columns.map((column) => [column, ''])),
  };
}

function validateDraft(values: CreateTableFormValue): string | undefined {
  if (!values.name.trim()) return '请填写完整表名';
  if (/\s/.test(values.name.trim())) return '完整表名不能包含空格';
  const names = values.columns.map((column) => column.name.trim());
  if (names.some((name) => !name)) return '列名不能为空';
  if (new Set(names).size !== names.length) return '列名不能重复';
  const primaryKey = values.columns.filter((column) => column.key).map((column) => column.name.trim());
  if (!primaryKey.length) return '至少需要一个主键列';
  for (const column of values.columns) {
    if (!column.key && !column.nullable && !column.defaultValue?.trim()) {
      return `非空列 ${column.name} 必须填写默认值`;
    }
    if (column.type === 'DECIMAL') {
      if (!column.precision || column.scale === null || column.scale === undefined) return `列 ${column.name} 需要 precision/scale`;
      if (column.scale > column.precision) return `列 ${column.name} 的 scale 不能大于 precision`;
    }
    if (column.type === 'VARCHAR' && !column.length) return `列 ${column.name} 需要 length`;
  }
  for (const partition of values.hashPartitions) {
    if (!partition.columns.length) return '每个 Hash 分区至少选择一列';
    if (partition.columns.some((name) => !primaryKey.includes(name))) return 'Hash 分区列必须来自主键列';
    if (!Number.isInteger(partition.buckets) || partition.buckets < 1) return 'Hash 桶数必须为正整数';
    if (!Number.isInteger(partition.seed ?? 0) || (partition.seed ?? 0) < 0) return 'Hash seed 必须为非负整数';
  }
  if (values.rangePartitionColumns.length) {
    const prefix = primaryKey.slice(0, values.rangePartitionColumns.length);
    if (prefix.join(',') !== values.rangePartitionColumns.join(',')) return 'Range 分区列必须是主键列的有序前缀';
    if (!values.rangePartitions.length) return 'Range 分区至少需要一个边界定义';
  }
  return undefined;
}

function CreateTableForm({ onClose, onSubmit }: Omit<CreateTableModalProps, 'open'>) {
  const [form] = Form.useForm<CreateTableFormValue>();
  const [step, setStep] = useState(0);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string>();
  const { message } = App.useApp();
  const values = Form.useWatch([], form) as CreateTableFormValue | undefined;
  const columns = values?.columns ?? [];
  const rangeColumns = values?.rangePartitionColumns ?? [];
  const primaryKey = columns.filter((column) => column?.key && column.name).map((column) => column.name);

  const preview = useMemo(() => {
    if (!values?.name || !values.columns?.length) return { ddl: '', json: '' };
    try {
      const request = planCreateTable(values);
      return { ddl: createTableDdl(request), json: JSON.stringify(request, null, 2) };
    } catch (reason) {
      return { ddl: '', json: '', error: reason instanceof Error ? reason.message : '预览生成失败' };
    }
  }, [values]);

  const next = async () => {
    setError(undefined);
    try {
      const current = await form.validateFields();
      const validation = validateDraft(current);
      if (validation) throw new Error(validation);
      setStep((currentStep) => Math.min(2, currentStep + 1));
    } catch (reason) {
      if (reason instanceof Error && reason.message && !reason.message.startsWith('Validation failed')) {
        setError(reason.message);
      }
    }
  };

  const submit = async (current: CreateTableFormValue) => {
    setError(undefined);
    const validation = validateDraft(current);
    if (validation) {
      setError(validation);
      return;
    }
    setSaving(true);
    try {
      await onSubmit(planCreateTable(current));
    } catch (reason) {
      const text = reason instanceof Error ? reason.message : '建表任务执行失败';
      setError(text);
      message.error(text);
    } finally {
      setSaving(false);
    }
  };

  const changeRangeColumns = (nextColumns: string[]) => {
    const current = (form.getFieldValue('rangePartitions') ?? []) as RangeFormValue[];
    const ranges = current.length
      ? current.map((range) => ({
        lower: Object.fromEntries(nextColumns.map((column) => [column, range.lower?.[column] ?? ''])),
        upper: Object.fromEntries(nextColumns.map((column) => [column, range.upper?.[column] ?? ''])),
      }))
      : [emptyRange(nextColumns)];
    form.setFieldsValue({ rangePartitionColumns: nextColumns, rangePartitions: ranges });
  };

  return (
    <>
      {error && <Alert className="section-gap-small" type="error" showIcon message={error} />}
      <Steps size="small" current={step} items={STEPS} className="kudu-create-steps" />
      <Form
        id="kudu-create-table-form"
        form={form}
        layout="vertical"
        initialValues={{
          name: '',
          numReplicas: 1,
          columns: [{ name: 'id', type: 'INT32', key: true, nullable: false, precision: null, scale: null, length: null, encoding: null, compression: null, blockSizeBytes: null }],
          hashPartitions: [],
          rangePartitionColumns: [],
          rangePartitions: [],
        }}
        onFinish={submit}
        requiredMark="optional"
      >
        <div className={step === 0 ? 'kudu-create-step' : 'kudu-create-step kudu-create-step--hidden'}>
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
              <Form.Item name="owner" label="所有者"><Input placeholder="可选" /></Form.Item>
            </Col>
          </Row>
          <Form.Item name="comment" label="表注释"><Input placeholder="可选" /></Form.Item>

          <div className="form-section-title form-section-title--with-action">
            <span>列定义</span>
            <Button icon={<PlusOutlined />} onClick={() => form.setFieldsValue({ columns: [...(form.getFieldValue('columns') ?? []), { name: '', type: 'STRING', key: false, nullable: true }] })}>添加列</Button>
          </div>
          <Form.List name="columns" rules={[{ validator: async (_, fields) => { if (!fields?.length) throw new Error('至少定义一列'); } }]}>
            {(fields, { remove }) => (
              <Space direction="vertical" size="middle" className="full-width">
                {fields.map((field) => (
                  <div key={field.key} className="kudu-column-editor">
                    <div className="kudu-column-editor__heading">
                      <Typography.Text strong>列 {field.name + 1}</Typography.Text>
                      <Button type="text" danger icon={<DeleteOutlined />} disabled={fields.length <= 1} onClick={() => remove(field.name)}>删除列</Button>
                    </div>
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
                        <Form.Item name={[field.name, 'key']} label="主键" valuePropName="checked"><Switch size="small" /></Form.Item>
                      </Col>
                      <Col xs={12} md={5}>
                        <Form.Item name={[field.name, 'nullable']} label="允许 NULL" valuePropName="checked"><Switch size="small" /></Form.Item>
                      </Col>
                    </Row>
                    <Row gutter={12} align="bottom">
                      <Col xs={24} md={8}><TypeAttributes form={form} field={field} /></Col>
                      <Col xs={24} md={8}>
                        <Form.Item name={[field.name, 'defaultValue']} label="默认值" extra="按字符串提交，由 Worker 按列类型解析。"><Input placeholder="可选；非空列必填" /></Form.Item>
                      </Col>
                      <Col xs={24} md={8}>
                        <Form.Item name={[field.name, 'comment']} label="列注释"><Input placeholder="可选" /></Form.Item>
                      </Col>
                    </Row>
                    <Row gutter={12}>
                      <Col xs={24} md={8}>
                        <Form.Item name={[field.name, 'encoding']} label="编码">
                          <Select allowClear placeholder="AUTO / 默认" options={KUDU_ENCODINGS.map((value) => ({ value }))} />
                        </Form.Item>
                      </Col>
                      <Col xs={24} md={8}>
                        <Form.Item name={[field.name, 'compression']} label="压缩">
                          <Select allowClear placeholder="DEFAULT / 默认" options={KUDU_COMPRESSIONS.map((value) => ({ value }))} />
                        </Form.Item>
                      </Col>
                      <Col xs={24} md={8}>
                        <Form.Item name={[field.name, 'blockSizeBytes']} label="块大小（字节）">
                          <InputNumber min={1} precision={0} placeholder="可选" style={{ width: '100%' }} />
                        </Form.Item>
                      </Col>
                    </Row>
                  </div>
                ))}
              </Space>
            )}
          </Form.List>
        </div>

        <div className={step === 1 ? 'kudu-create-step' : 'kudu-create-step kudu-create-step--hidden'}>
          <div className="form-section-title form-section-title--with-action">
            <span>Hash 分区</span>
            <Button icon={<PlusOutlined />} disabled={!primaryKey.length} onClick={() => form.setFieldsValue({ hashPartitions: [...(form.getFieldValue('hashPartitions') ?? []), { columns: primaryKey.slice(0, 1), buckets: 4, seed: 0 }] })}>添加 Hash 组</Button>
          </div>
          <Form.List name="hashPartitions">
            {(fields, { remove }) => fields.length ? (
              <Space direction="vertical" size="middle" className="full-width">
                {fields.map((field) => (
                  <div className="kudu-partition-editor" key={field.key}>
                    <Typography.Text strong>Hash 分区 {field.name + 1}</Typography.Text>
                    <Row gutter={12} align="bottom">
                      <Col xs={24} md={12}>
                        <Form.Item name={[field.name, 'columns']} label="分区列（主键）" rules={[{ required: true, message: '至少选择一列' }]}>
                          <Select mode="multiple" placeholder="选择一个或多个主键列" options={primaryKey.map((name) => ({ value: name, label: name }))} />
                        </Form.Item>
                      </Col>
                      <Col xs={12} md={6}>
                        <Form.Item name={[field.name, 'buckets']} label="Buckets" rules={[{ required: true, message: '请输入桶数' }]}>
                          <InputNumber min={1} precision={0} style={{ width: '100%' }} />
                        </Form.Item>
                      </Col>
                      <Col xs={12} md={6}>
                        <Form.Item name={[field.name, 'seed']} label="Seed"><InputNumber min={0} precision={0} style={{ width: '100%' }} /></Form.Item>
                        <Button type="text" danger icon={<DeleteOutlined />} onClick={() => remove(field.name)}>删除 Hash 组</Button>
                      </Col>
                    </Row>
                  </div>
                ))}
              </Space>
            ) : <Typography.Text type="secondary">未配置 Hash 分区；可由 Kudu 使用默认单分区。</Typography.Text>
          }
          </Form.List>

          <div className="form-section-title form-section-title--with-action">
            <span>Range 分区</span>
            <Button icon={<PlusOutlined />} disabled={!rangeColumns.length} onClick={() => form.setFieldsValue({ rangePartitions: [...(form.getFieldValue('rangePartitions') ?? []), emptyRange(rangeColumns)] })}>添加 Range 分区</Button>
          </div>
          <Form.Item name="rangePartitionColumns" label="Range 主键列" extra="按主键顺序选择前缀；UNIXTIME_MICROS 边界支持微秒整数或 YYYY-MM-DDTHH:mm:ss.ffffff。">
            <Select
              mode="multiple"
              allowClear
              placeholder="选择主键前缀"
              options={primaryKey.map((name) => ({ value: name, label: name }))}
              onChange={changeRangeColumns}
            />
          </Form.Item>
          {rangeColumns.length > 0 && (
            <Form.List name="rangePartitions">
              {(fields, { remove }) => (
                <Space direction="vertical" size="middle" className="full-width">
                  {fields.map((field) => (
                    <div className="kudu-partition-editor" key={field.key}>
                      <div className="kudu-column-editor__heading">
                        <Typography.Text strong>Range 分区 {field.name + 1}</Typography.Text>
                        <Button type="text" danger icon={<DeleteOutlined />} disabled={fields.length <= 1} onClick={() => remove(field.name)}>删除分区</Button>
                      </div>
                      <Row gutter={12}>
                        {rangeColumns.map((column) => (
                          <Col xs={24} md={12} key={`lower-${column}`}>
                            <Form.Item name={[field.name, 'lower', column]} label={`${column} 下界`} extra="留空表示无界">
                              <Input className="mono" placeholder="含下界；留空 = 无界" />
                            </Form.Item>
                          </Col>
                        ))}
                        {rangeColumns.map((column) => (
                          <Col xs={24} md={12} key={`upper-${column}`}>
                            <Form.Item name={[field.name, 'upper', column]} label={`${column} 上界`} extra="留空表示无界">
                              <Input className="mono" placeholder="不含上界；留空 = 无界" />
                            </Form.Item>
                          </Col>
                        ))}
                      </Row>
                    </div>
                  ))}
                </Space>
              )}
            </Form.List>
          )}
          <Alert className="section-gap-small" type="info" showIcon message="Range 下界包含、上界不包含；多个 Hash 组会与 Range 边界组合成多个 Tablet。" />
        </div>

        <div className={step === 2 ? 'kudu-create-step' : 'kudu-create-step kudu-create-step--hidden'}>
          {preview.error && <Alert type="error" showIcon message={preview.error} />}
          <Typography.Title level={5}>DDL 预览</Typography.Title>
          <pre className="kudu-code-preview">{preview.ddl || '完善表名和列定义后生成预览'}</pre>
          <Typography.Title level={5} className="section-gap-small">请求 JSON</Typography.Title>
          <pre className="kudu-code-preview">{preview.json || '—'}</pre>
          <Alert className="section-gap-small" type="warning" showIcon message="提交后将通过异步 Job 创建表；预览不会执行任何操作。" />
        </div>
      </Form>
      <div className="modal-actions">
        <Space>
          <Button onClick={onClose} disabled={saving}>取消</Button>
          {step > 0 && <Button disabled={saving} onClick={() => setStep((current) => current - 1)}>上一步</Button>}
        </Space>
        {step < 2 ? (
          <Button type="primary" onClick={() => void next()}>下一步</Button>
        ) : (
          <Button type="primary" htmlType="submit" form="kudu-create-table-form" loading={saving}>提交建表任务</Button>
        )}
      </div>
    </>
  );
}

export function CreateTableModal({ open, onClose, onSubmit }: CreateTableModalProps) {
  return (
    <Modal
      title="新建 Kudu 表"
      open={open}
      onCancel={onClose}
      footer={null}
      width={1120}
      destroyOnHidden
      maskClosable={false}
    >
      {open && <CreateTableForm onClose={onClose} onSubmit={onSubmit} />}
    </Modal>
  );
}
