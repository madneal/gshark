import service from '@/utils/request'

export const getScanLogList = (params, config = {}) => {
    return service({
        url: '/scanLog/getScanLogList',
        method: 'get',
        params,
        donNotShowLoading: true,
        ...config
    })
}

export const getScanLogOverview = (config = {}) => {
    return service({
        url: '/scanLog/getScanLogOverview',
        method: 'get',
        donNotShowLoading: true,
        ...config
    })
}
