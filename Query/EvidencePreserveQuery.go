package Query

import (
	"BHLayer2Node/paradigm"
	"fmt"
	"sort"
)

/***
	存证溯源界面
***/

// BasicEvidencePreserveTaskQuery 针对Task的Query，除了请求不同，其它一样，这是里通用的类
type BasicEvidencePreserveTaskQuery struct {
	paradigm.BasicChannelQuery
}

func (q *BasicEvidencePreserveTaskQuery) GenerateResponse(data interface{}) paradigm.Response {
	task := data.(*paradigm.Task)
	// 要展示的内容
	// 1.任务的基本信息
	info := make(map[string]interface{})
	info["taskID"] = task.Sign             // 任务标识
	info["taskName"] = task.Name           // 任务名称
	info["total"] = task.Size              // 任务合成总量
	info["process"] = task.Process         // 已合成的数量
	info["schedule"] = len(task.Schedules) // 调度数量
	info["commit"] = len(task.Schedules)   // 提交的slot的数量 todo
	info["params"] = task.Params           // 任务的一些参数，包括模型、输入、数据集等，待定 todo
	info["model"] = paradigm.ModelTypeToString(task.Model)
	info["dataset"] = task.GetDataset()
	info["status"] = task.Status
	// 2. 交易的基本信息
	tx := make(map[string]interface{})
	tx["txHash"] = safeReceiptTxHash(task.TxReceipt)            // 交易哈希
	tx["blockHash"] = task.TxBlockHash                          // 区块哈希 TODO @XQ 如果Receipt里没有，那么就想办法在上链的时候拿到然后放到task里
	tx["blockHeight"] = safeReceiptBlockHeight(task.TxReceipt)  // 区块高度
	tx["contractAddress"] = safeReceiptContract(task.TxReceipt) // 合约地址
	tx["abi"] = "InitTask"                                      // todo @XQ 根据你的合约修改，这里因为是查询Task，所以就是Task初始化的那个交易接口
	tx["MerkleRoot"] = safeReceiptMerkleRoot(task.TxReceipt)    // todo @XQ 看一下这个东西要怎么拿到root以及怎么验证，这里暂时后面要改成只有一个root
	tx["MerkleProof"] = safeReceiptProof(task.TxReceipt)        // todo @XQ 这里就是正常的proof
	// 验证merkleRoot
	// if !paradigm.VerifyMerkleRoot(task.TxReceipt, task.TxBlock) {
	// 	LogWriter.Log("ERROR", "Merkle proof verification FAILED ❌")
	// 	return paradigm.NewErrorResponse(paradigm.ValueError, "MerkleRoot Verify Failed")
	// } else {
	// 	LogWriter.Log("DEBUG", "Merkle proof verification PASSED ✅")
	// }
	// 3. 时间轴 展示于前端左下角，即该Task在不同epoch里的具体情况
	// 根据epoch得到时间轴，就是一些字符串 TODO 看一下具体的格式
	timeline := make([][2]string, 0) // 这里暂时就先写成这样
	// 第一个时间是initTask的时间 TODO @XQ 所以每一笔交易在上链的时候都要记录时间，可以作为一个字段放在Task/Slot/Epoch中
	timeline = append(timeline, [2]string{"initTask Time", fmt.Sprintf("向区块链提交合成任务, 任务标识: %s, 交易哈希: %s", task.Sign, safeReceiptTxHash(task.TxReceipt))}) // 这里的时间要换成具体的时间，然后后面的文字就中文吧，因为前端要求是中文
	// 然后根据epoch来写,写在下面
	totalCommitNumber, totalInvalidNumber, totalSlotNumber := 0, 0, 0
	epochs := make([]int32, 0)               // 这里是epoch的列表，因为会有一些epoch是空的，所以这里后面要排序，下面用一个map
	epochSlotMap := make(map[int32][3]int32) // 这里映射某个epoch该任务的提交数量和invalid数量和合成总量
	//4. Schedule 列表
	schedules := make([]map[string]interface{}, 0)
	for _, schedule := range task.Schedules {
		scheduleInfo := make(map[string]interface{})
		scheduleInfo["scheduleID"] = schedule.ScheduleID         // 这里前端要加上“Schedule”
		scheduleInfo["scheduleSize"] = schedule.Size             // 调度的总量
		scheduleInfo["scheduleNumber"] = len(schedule.NodeIDMap) // 调度节点的数量
		totalSlotNumber += len(schedule.Slots)
		process, nbCommit, nbInvalid := int32(0), 0, 0
		slots := make([]map[string]interface{}, 0)
		// 所有的slot
		for _, slot := range schedule.Slots {
			epoch := slot.Epoch
			if epoch != -1 {
				if _, exist := epochSlotMap[epoch]; !exist {
					epochSlotMap[epoch] = [3]int32{0, 0, 0}
					epochs = append(epochs, epoch)
				}
			}
			if slot.Status == paradigm.Finished {
				nbCommit++
				process += slot.CommitSlot.Process
				totalCommitNumber++
				result := epochSlotMap[epoch]
				result[2] += slot.CommitSlot.Process
				result[0]++
				epochSlotMap[epoch] = result

			}
			if slot.Status == paradigm.Failed {
				nbInvalid++
				totalInvalidNumber++
				result := epochSlotMap[epoch]
				result[1]++
				epochSlotMap[epoch] = result
			}
			slots = append(slots, slot.Json())
		}
		scheduleInfo["slots"] = slots
		scheduleInfo["process"] = process
		scheduleInfo["commitNumber"] = nbCommit
		scheduleInfo["invalidNumber"] = nbInvalid
		schedules = append(schedules, scheduleInfo)
	}
	// 5. 合成进度，每个epoch一共合成了多少数据
	epochProcess := make([]int32, 0) // TODO

	// 6. 调度完成情况
	scheduleDistribution := [3]int{totalCommitNumber, totalInvalidNumber, totalSlotNumber - totalCommitNumber - totalInvalidNumber}
	// 处理timeline
	sort.Slice(epochs, func(i int, j int) bool {
		return epochs[i] < epochs[j]
	})
	for _, epoch := range epochs {
		epochData := epochSlotMap[epoch]
		nbCommitInEpoch, nbInvalidInEpoch, synthData := epochData[0], epochData[1], epochData[2]
		timeline = append(timeline, [2]string{fmt.Sprintf("Epoch %d", epoch), fmt.Sprintf("提交单元数: %d, 检测异常单元数: %d, 合成数据: %d ", nbCommitInEpoch, nbInvalidInEpoch, synthData)}) // TODO
		epochProcess = append(epochProcess, synthData)
	}
	response := make(map[string]interface{})
	response["task_info"] = info
	response["tx_info"] = tx
	response["timeline"] = timeline
	response["schedules"] = schedules
	response["epochs"] = epochs
	response["epochData"] = epochSlotMap
	response["epochProcessData"] = epochProcess
	response["scheduleDistributionData"] = scheduleDistribution
	return paradigm.NewSuccessResponse(response)

}

// EvidencePreserveTaskTxQuery 根据交易哈希查询Task
// 查询Http Json格式:
/***
{
	"query": "EvidencePreserveTaskTxQuery",
	"txHash": "0x123456",
}
***/
// 传入Task生成response
type EvidencePreserveTaskTxQuery struct {
	TxHash string // 交易哈希
	//responseChannel chan paradigm.Response
	BasicEvidencePreserveTaskQuery
}

func (q *EvidencePreserveTaskTxQuery) ParseRawDataFromHttpEngine(rawData map[interface{}]interface{}) bool {
	if txHash, ok := rawData["txHash"].(string); ok {
		q.TxHash = txHash
		return true
	}
	return false
}
func (q *EvidencePreserveTaskTxQuery) ToHttpJson() map[string]interface{} {
	return map[string]interface{}{"query": "EvidencePreserveTaskTxQuery", "txHash": q.TxHash}
}

// EvidencePreserveTaskIDQuery 根据任务ID查询Task
// 查询Http Json格式:
/***
{
	"query": "EvidencePreserveTaskIDQuery",
	"taskID": "FakeSign-123456",
}
***/

type EvidencePreserveTaskIDQuery struct {
	TaskID paradigm.TaskHash
	BasicEvidencePreserveTaskQuery
}

func (q *EvidencePreserveTaskIDQuery) ParseRawDataFromHttpEngine(rawData map[interface{}]interface{}) bool {
	if taskID, ok := rawData["taskID"].(string); ok {
		q.TaskID = taskID
		return true
	}
	return false
}
func (q *EvidencePreserveTaskIDQuery) ToHttpJson() map[string]interface{} {
	return map[string]interface{}{"query": "EvidencePreserveTaskIDQuery", "taskID": q.TaskID}
}

// BasicEvidencePreserveEpochQuery 针对Epoch的Query，除了请求不同，其它一样，这是里通用的类
type BasicEvidencePreserveEpochQuery struct {
	//responseChannel chan paradigm.Response
	paradigm.BasicChannelQuery
}

func (q *BasicEvidencePreserveEpochQuery) GenerateResponse(data interface{}) paradigm.Response {
	epoch := data.(*paradigm.DevEpoch)
	// 要展示的内容
	// 1. Epoch的基本信息
	info := make(map[string]interface{})
	info["epochID"] = epoch.EpochID // epochID
	info["nbInvalid"] = len(epoch.Invalids)
	info["nbTasks"] = len(epoch.InitTasks)

	//计算单元数
	nbCommits := 0
	nbJustified := 0
	NbFinalized := 0
	for _, slots := range epoch.Commits {
		nbCommits += len(slots)
	}
	for _, slots := range epoch.Justifieds {
		nbJustified += len(slots)
	}
	for _, slots := range epoch.Finalizes {
		NbFinalized += len(slots)
	}
	info["nbCommit"] = nbCommits
	info["nbJustified"] = nbJustified
	info["nbFinalized"] = NbFinalized
	epochProcess := make(map[string]int32)
	for _, modelName := range paradigm.GetStatsModelNames() {
		epochProcess[modelName] = 0
	}
	for modelType, process := range epoch.Process {
		epochProcess[paradigm.ModelTypeToString(modelType)] = process
	}
	info["process"] = epochProcess

	// 2. 交易的基本信息
	tx := make(map[string]interface{})
	tx["txHash"] = safeReceiptTxHash(epoch.TxReceipt)            // 交易哈希
	tx["blockHash"] = epoch.TxBlockHash                          // 区块哈希 TODO @XQ 如果Receipt里没有，那么就想办法在上链的时候拿到然后放到task里
	tx["blockHeight"] = safeReceiptBlockHeight(epoch.TxReceipt)  // 区块高度
	tx["contractAddress"] = safeReceiptContract(epoch.TxReceipt) // 合约地址
	tx["abi"] = "EpochRecord"                                    // todo @XQ 根据你的合约修改，这里因为是查询Epoch，所以就是更新Epoch的那个交易接口
	tx["MerkleRoot"] = safeReceiptMerkleRoot(epoch.TxReceipt)    // todo @XQ 看一下这个东西要怎么拿到root以及怎么验证，这里暂时后面要改成只有一个root
	tx["MerkleProof"] = safeReceiptProof(epoch.TxReceipt)        // todo @XQ 这里就是正常的proof
	// 验证merkleRoot
	// if !paradigm.VerifyMerkleRoot(epoch.TxReceipt, epoch.TxBlock) {
	// 	LogWriter.Log("ERROR", "Merkle proof verification FAILED ❌")
	// 	return paradigm.NewErrorResponse(paradigm.ValueError, "MerkleRoot Verify Failed")
	// } else {
	// 	LogWriter.Log("DEBUG", "Merkle proof verification PASSED ✅")
	// }
	// 3. Heartbeat信息，这里就是指节点状态情况, 展示在左下角
	// TODO 这个部分等待Monitor部分更新完再加
	heartbeat := make([]int, 0) // 就是异常的节点信息，如果没有展示empty页面
	// 4. slot信息, commit/finalized/invalid，前两个展示在过程查证，后者展示在异常溯源（左下角）
	//slots := make(map[interface{}]interface{})
	//commitInfo := make(map[interface{}]interface{})

	commitInfo := make([]map[string]interface{}, 0)
	for modelType, slotHashes := range epoch.Commits {
		for _, slotHash := range slotHashes {
			if slot, exists := epoch.SlotMap[slotHash]; exists {
				slotView := slot.Json()
				slotView["model"] = paradigm.ModelTypeToString(modelType)
				commitInfo = append(commitInfo, slotView)
			}
		}
	}
	// for modelType, slots := range epoch.Commits {
	// 	for _, slot := range slots {
	// 		slotView := slot.Json()
	// 		slotView["model"] = paradigm.ModelTypeToString(modelType)
	// 		commitInfo = append(commitInfo, slotView)
	// 	}
	// }
	taskProcessDistribution := make(map[paradigm.TaskHash]map[string]interface{})
	finalizedInfo := make([]map[string]interface{}, 0)
	for modelType, slotHashes := range epoch.Finalizes {
		for _, slotHash := range slotHashes {
			if slot, exists := epoch.SlotMap[slotHash]; exists {
				slotView := slot.Json()
				slotView["model"] = paradigm.ModelTypeToString(modelType)
				finalizedInfo = append(finalizedInfo, slotView)

				if _, exist := taskProcessDistribution[slot.TaskID]; !exist {
					taskProcess := make(map[string]interface{})
					taskProcess["model"] = paradigm.ModelTypeToString(modelType)
					taskProcess["schedule"] = int32(0)
					taskProcessDistribution[slot.TaskID] = taskProcess
				}

				taskProcessDistribution[slot.TaskID]["schedule"] = taskProcessDistribution[slot.TaskID]["schedule"].(int32) + slot.ScheduleSize
			}
		}
	}
	// for modelType, slots := range epoch.Finalizes {
	// 	for _, slot := range slots {
	// 		slotView := slot.Json()
	// 		slotView["model"] = paradigm.ModelTypeToString(modelType)
	// 		finalizedInfo = append(finalizedInfo, slotView)
	// 		if _, exist := taskProcessDistribution[slot.TaskID]; !exist {
	// 			taskProcess := make(map[string]interface{})
	// 			taskProcess["model"] = paradigm.ModelTypeToString(modelType)
	// 			taskProcess["schedule"] = int32(0)
	// 			taskProcessDistribution[slot.TaskID] = taskProcess
	// 		}
	// 		// TODO 如果还保留这里的一部分的话，这里的ScheduleSize要改，加一个字段，acceptSize
	// 		taskProcessDistribution[slot.TaskID]["schedule"] = taskProcessDistribution[slot.TaskID]["schedule"].(int32) + slot.ScheduleSize
	// 	}
	// }

	invalidSlot := make([]map[string]interface{}, 0)
	for _, slot := range epoch.Invalids {
		invalidSlot = append(invalidSlot, slot.Json())
	}

	initTaskInfo := make([]map[string]interface{}, 0)
	for _, task := range epoch.InitTasks {
		taskInfo := make(map[string]interface{})
		taskInfo["taskID"] = task.Sign
		taskInfo["taskName"] = task.Name
		taskInfo["TxHash"] = safeReceiptTxHash(task.TxReceipt)
		taskInfo["Total"] = task.Size
		taskInfo["Process"] = task.Process
		taskInfo["Model"] = task.Model
		taskInfo["Status"] = task.Status
		initTaskInfo = append(initTaskInfo, taskInfo)
	}
	// 5. 可视化图表1：各种slot的组成饼图，即上面的nbCommit, nbJustified, nbFinalized, nbInvalid
	// 6. 不同任务的完成总量, 即taskDistribution
	response := make(map[string]interface{})
	response["epoch_info"] = info
	response["tx_info"] = tx
	response["heartbeat"] = heartbeat
	response["commit"] = commitInfo
	response["finalized"] = finalizedInfo
	response["invalidSlot"] = invalidSlot
	response["taskProcessDistributionData"] = taskProcessDistribution
	return paradigm.NewSuccessResponse(response)
}

// EvidencePreserveEpochIDQuery 根据EpochID查询Epoch
type EvidencePreserveEpochIDQuery struct {
	EpochID int32
	BasicEvidencePreserveEpochQuery
}

func (q *EvidencePreserveEpochIDQuery) ParseRawDataFromHttpEngine(rawData map[interface{}]interface{}) bool {
	if epochID, ok := rawData["epochID"]; ok {
		//fmt.Println(epochID)
		q.EpochID = int32(epochID.(int))
		//fmt.Println(q.EpochID)
		return true
	}
	return false
}
func (q *EvidencePreserveEpochIDQuery) ToHttpJson() map[string]interface{} {
	return map[string]interface{}{"query": "EvidencePreserveEpochIDQuery", "epochID": q.EpochID}
}

// EvidencePreserveEpochTxQuery 根据交易哈希查询Epoch
type EvidencePreserveEpochTxQuery struct {
	TxHash string
	BasicEvidencePreserveEpochQuery
}

func (q *EvidencePreserveEpochTxQuery) ParseRawDataFromHttpEngine(rawData map[interface{}]interface{}) bool {
	if txHash, ok := rawData["txHash"].(string); ok {
		q.TxHash = txHash
		return true
	}
	return false
}
func (q *EvidencePreserveEpochTxQuery) ToHttpJson() map[string]interface{} {
	return map[string]interface{}{"query": "EvidencePreserveEpochTxQuery", "txHash": q.TxHash}
}

// TODO 这里如果参数解析错误直接返回ValueError

func NewEvidencePreserveTaskTxQuery(rawData map[interface{}]interface{}) *EvidencePreserveTaskTxQuery {
	//responseChannel := make(chan paradigm.Response, 1)
	query := new(EvidencePreserveTaskTxQuery)
	query.ParseRawDataFromHttpEngine(rawData)
	query.BasicChannelQuery = paradigm.NewBasicChannelQuery()
	return query
}
func NewEvidencePreserveTaskIDQuery(rawData map[interface{}]interface{}) *EvidencePreserveTaskIDQuery {
	//responseChannel := make(chan paradigm.Response, 1)
	query := new(EvidencePreserveTaskIDQuery)
	query.ParseRawDataFromHttpEngine(rawData)
	query.BasicChannelQuery = paradigm.NewBasicChannelQuery()
	return query
}
func NewEvidencePreserveEpochTxQuery(rawData map[interface{}]interface{}) *EvidencePreserveEpochTxQuery {
	//responseChannel := make(chan paradigm.Response, 1)
	query := new(EvidencePreserveEpochTxQuery)
	query.ParseRawDataFromHttpEngine(rawData)
	//query.responseChannel = responseChannel
	query.BasicChannelQuery = paradigm.NewBasicChannelQuery()

	return query
}
func NewEvidencePreserveEpochIDQuery(rawData map[interface{}]interface{}) *EvidencePreserveEpochIDQuery {
	//responseChannel := make(chan paradigm.Response, 1)
	query := new(EvidencePreserveEpochIDQuery)
	query.ParseRawDataFromHttpEngine(rawData)
	//query.responseChannel = responseChannel
	query.BasicChannelQuery = paradigm.NewBasicChannelQuery()

	return query
}
