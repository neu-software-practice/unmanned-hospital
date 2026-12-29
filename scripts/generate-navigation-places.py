"""Build the demo display-content seed from the map's stable room IDs.

Descriptions explain general room purposes in the fictional demo map, not opening
hours or clinical preparation instructions. Rerunning the SQL preserves edits.
"""
import argparse
import json
import re
from pathlib import Path


EXACT = {
    '影像质控室': '用于医学影像质量检查、质量记录和相关管理工作，属于工作人员用房。',
    '影像阅片室': '用于影像医师查看检查图像、讨论和分析影像资料，属于工作人员用房。',
    '影像设备控制室': '用于操作和监控影像检查设备，属于工作人员用房。',
    '门诊大厅': '门诊出入和通行的主要区域，可在此查看楼层与科室指引。',
    '采血处': '用于门诊抽血采样，请按检查单和叫号提示前往。',
    '药房': '用于处方药品调配和领取，请按处方与取药提示办理。',
    '挂号收费': '用于办理门诊挂号、缴费及相关费用咨询。',
    '报告领取': '用于领取或打印检查报告，也可在患者端查看已发布的报告。',
    'CT 检查': '用于开展CT影像检查，请核对检查单并按叫号安排前往。',
    'CT检查': '用于开展CT影像检查，请核对检查单并按叫号安排前往。',
    '超声检查': '用于开展超声检查，请核对检查单并按叫号安排前往。',
    '心电图室': '用于开展心电图检查，请按检查单与现场叫号安排前往。',
    '脑电图室': '用于开展脑电图检查，请按检查单与现场安排前往。',
    '肌电图室': '用于开展肌电图检查，请按检查单与现场安排前往。',
    '影像介入室': '用于影像引导下的诊疗操作，请按医护人员安排进入。',
    '病理技术室': '用于病理标本处理与制片等技术工作，属于工作人员用房。',
    '病理诊断室': '用于病理医师查看切片及开展诊断相关工作，属于工作人员用房。',
    '标本前处理室': '用于检验前的标本接收、整理和处理，属于工作人员用房。',
    '标本冷藏室': '用于按要求冷藏保存检验标本，属于工作人员用房。',
    '内镜清洗消毒室': '用于内镜器械的清洗和消毒，属于工作人员作业区域。',
    '母婴室': '供哺乳、照护婴幼儿及更换尿布使用。',
    '配奶间': '用于配奶及相关用品准备，请遵守现场使用要求。',
    '饮水间': '提供饮水与取水空间，请留意热水和现场标识。',
    '轮椅借用处': '用于咨询和办理轮椅借用，请向现场工作人员确认借还方式。',
    '门诊用药咨询室': '用于向药学工作人员咨询处方药品使用相关问题。',
    '儿童测量室': '用于儿童身高、体重等基础测量，请按医护人员安排前往。',
    '儿童疫苗接种室': '用于开展儿童疫苗接种，请按接种安排和现场流程办理。',
    '接种登记室': '用于办理接种信息登记与相关材料核对。',
    '儿童康复训练室': '用于开展儿童康复训练，请按预约和专业人员安排前往。',
    '麻醉评估室': '用于麻醉相关评估与沟通，请按诊疗安排前往。',
    '镇静评估室': '用于镇静相关评估与沟通，请按诊疗安排前往。',
    '内镜术前评估室': '用于内镜诊疗前的评估与信息核对，请按医护人员安排前往。',
    '门诊手术室': '用于开展门诊手术及相关操作，须按医护人员安排进入。',
    '急诊抢救室': '用于急诊抢救和紧急诊疗，请遵从现场医护人员指引。',
    '急诊监护室': '用于急诊患者的监护与诊疗，请按医护人员安排进入。',
    '急诊隔离缓冲间': '用于隔离诊疗区域的过渡和防护准备，请按工作人员指引通行。',
    '急诊缝合室': '用于伤口缝合等处置，请按医护人员安排前往。',
    '急诊雾化室': '用于开展雾化治疗，请按医护人员安排使用。',
    '儿科雾化室': '用于儿童雾化治疗，请按医护人员安排使用。',
    '急诊接诊室': '用于急诊患者接诊，请按预检分诊及现场指引前往。',
    '内镜诊疗室': '用于开展内镜诊疗，请按检查单及医护人员安排前往。',
    '日间内镜治疗室': '用于日间内镜诊疗，请按预约及医护人员安排前往。',
    '消化内镜复苏室': '用于内镜诊疗后的复苏观察，须按医护人员安排使用。',
    '留观室': '用于诊疗后的留院观察，请按医护人员安排使用。',
    '内科病区入口': '内科住院区域的出入口，请遵守病区通行与探视安排。',
    '外科病区入口': '外科住院区域的出入口，请遵守病区通行与探视安排。',
    '骨科病区入口': '骨科住院区域的出入口，请遵守病区通行与探视安排。',
    '病房入口': '住院病房区域的出入口，请遵守病区通行与探视安排。',
    '住院诊疗室': '用于住院患者诊疗与沟通，请按病区医护人员安排前往。',
}

RULES = [
    ('卫生间', '供如厕、洗手使用；无障碍设施与使用方式请查看门口标识。'),
    ('电梯', '连接不同楼层的电梯通行区域，可按楼层指引换层。'),
    ('楼梯', '连接不同楼层的楼梯通行区域，请留意台阶和通行方向。'),
    ('清洁|保洁', '用于清洁用品存放或保洁作业，属于工作人员使用区域。'),
    ('污物|医废', '用于污物或医疗废物的暂存与转运，属于工作人员作业区域。'),
    ('布草', '用于病区布草的存放与周转，属于工作人员用房。'),
    ('器材|器械|设备间|耗材|用品间|储物|库房|试剂库', '用于相关设备、器材或物资的存放与管理，属于工作人员用房。'),
    ('备药|配液', '用于药品或输液相关准备工作，属于工作人员用房。'),
    ('护士站', '病区或诊疗区域的护理工作站，可在此咨询护理流程与病区事务。'),
    ('保安|值班', '用于安保或医护人员值班工作，进入前请先联系工作人员。'),
    ('更衣', '供检查或工作前更换衣物使用，请遵守现场安排。'),
    ('标本.*接收|标本接收', '用于检验或病理标本的接收与登记，请按送检流程办理。'),
    ('检验室|采样室', '用于开展相应检验或采样工作，请按检查单及检验科安排前往。'),
    ('质控', '用于质量检查、记录与管理，属于工作人员使用区域。'),
    ('分诊|预检', '用于就诊前的信息核对与分诊，请向现场工作人员说明就诊安排。'),
    ('咨询|便民服务', '可在此咨询院内地点、就诊流程及相关服务。'),
    ('登记|预约', '用于办理相关检查或服务的登记、预约及信息核对。'),
    ('候诊|等候|留观区', '供候诊、等候或留观使用，请留意叫号和工作人员提示。'),
    ('休息', '供就诊或检查间隙休息使用，请保持通道畅通。'),
    ('宣教', '用于提供病区健康宣教与服务信息，可向护理人员咨询。'),
    ('观察|留观', '用于诊疗后的观察，请按医护人员安排使用。'),
    ('术前准备|检查准备', '用于诊疗或检查前的信息核对与准备，请按医护人员安排使用。'),
    ('换药', '用于伤口护理和换药，请按医护人员安排前往。'),
    ('输液|注射', '用于注射或输液治疗，请按医嘱及现场安排前往。'),
    ('治疗室|处置室', '用于治疗或相关处置，须按医护人员安排进入。'),
    ('病房', '用于住院患者诊疗、护理与休息，请遵守病区管理和探视安排。'),
    ('诊室$|门诊$', None),
    ('检查室$|试验室$|影像室$', None),
]

ZONES = {
    'service': ('公共服务区', '集中设置门诊公共服务与通行设施，可按现场指引办理事务或前往科室。'),
    'emergency': ('急诊诊疗区', '集中设置急诊接诊、治疗与观察空间，请遵从预检分诊及医护人员指引。'),
    'medicine': ('内科诊疗区', '集中设置内科门诊诊室与相关服务，请按预约科室和分诊安排前往。'),
    'surgery': ('外科诊疗区', '集中设置外科门诊诊室与相关服务，请按预约科室和分诊安排前往。'),
    'pediatrics': ('儿科诊疗区', '集中设置儿童门诊诊疗及相关服务，请按预约和分诊安排前往。'),
    'specialty': ('专科门诊区', '集中设置专科门诊诊室及配套服务，请核对预约科室后前往。'),
    'imaging': ('医学影像区', '集中设置影像检查及相关服务，请核对检查项目和叫号安排。'),
    'lab': ('医学检验区', '集中设置检验采样、标本处理及检验工作空间，请按检查单指引办理。'),
    'endoscopy': ('消化内镜区', '集中设置内镜检查、准备与观察空间，请按检查单及医护人员安排前往。'),
    'functional': ('功能检查区', '集中设置心电、肺功能等功能检查空间，请按检查项目和叫号安排前往。'),
    'medicalWard': ('内科住院区', '内科住院诊疗和护理区域，请遵守病区管理与探视安排。'),
    'surgicalWard': ('外科住院区', '外科住院诊疗和护理区域，请遵守病区管理与探视安排。'),
}


def describe(name):
    if name in EXACT:
        return EXACT[name]
    for pattern, text in RULES:
        if re.search(pattern, name):
            if text:
                return text
            if re.search('诊室$|门诊$', name):
                return f'用于{name.removesuffix("诊室").removesuffix("门诊")}门诊接诊与咨询，请按预约和分诊安排前往。'
            return f'用于开展{name.removesuffix("室")}，请按检查单和现场安排前往。'
    raise ValueError(f'地点缺少用途说明：{name}')


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--frontend-root', type=Path, required=True)
    args = parser.parse_args()
    root = Path(__file__).resolve().parents[1]
    anchors = json.loads((args.frontend_root / 'src/features/indoor-navigation/mock/room-anchors.json').read_text(encoding='utf-8'))
    navigation = json.loads((root / 'service/exam-scheduling/src/main/resources/navigation/locations.json').read_text(encoding='utf-8'))
    places = [(p['id'], p['name'], p['floor'], describe(p['name'])) for p in navigation]
    for floor, rooms in anchors.items():
        for index, room in enumerate(rooms, 1):
            places.append((f'model:demo-{floor}-{index:02}', room['name'], int(floor), describe(room['name'])))
    # Static core annotations use their existing IDs if not represented in the API catalog.
    for p in navigation:
        if not p['id'].startswith('demo-'):
            places.append((f"model:{p['id']}", p['name'], p['floor'], describe(p['name'])))
    for floor, keys in {1: ['service', 'emergency', 'medicine', 'surgery', 'pediatrics', 'specialty'],
                        2: ['service', 'imaging', 'lab', 'endoscopy', 'functional'],
                        3: ['service', 'medicalWard', 'surgicalWard']}.items():
        for key in keys:
            name, description = ZONES[key]
            places.append((f'area:{floor}:{key}', name, floor, description))
    def literal(value):
        return str(value) if isinstance(value, int) else "'" + value.replace("'", "''") + "'"
    values = ',\n'.join('(' + ','.join(map(literal, p)) + ')' for p in places)
    sql = ('-- Fictional map purposes. Preserve administrator edits when rerun.\n'
           'INSERT INTO ai_triage_navigation_places (place_id,name,floor,description) VALUES\n'
           + values + '\nON DUPLICATE KEY UPDATE place_id=place_id;\n')
    target = root / 'service/ai-triage/src/main/resources/navigation-place-demo-data.sql'
    target.write_text(sql, encoding='utf-8')
    print(f'Prepared {len(places)} place descriptions: {target}')


if __name__ == '__main__':
    main()
