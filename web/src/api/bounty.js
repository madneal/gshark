import service from '@/utils/request'

export const discoverBountyPrograms = (params) => {
  return service({
    url: '/bounty/discover',
    method: 'get',
    params
  })
}

export const extractBountyTargets = (data) => {
  return service({
    url: '/bounty/extractTargets',
    method: 'post',
    data
  })
}

export const getBountyProgramList = (params) => {
  return service({
    url: '/bounty/getProgramList',
    method: 'get',
    params
  })
}

export const createBountyProgram = (data) => {
  return service({
    url: '/bounty/createProgram',
    method: 'post',
    data
  })
}

export const updateBountyProgram = (data) => {
  return service({
    url: '/bounty/updateProgram',
    method: 'put',
    data
  })
}

export const syncBountyProgram = (data) => {
  return service({
    url: '/bounty/syncProgram',
    method: 'post',
    data
  })
}

export const switchBountyProgramStatus = (data) => {
  return service({
    url: '/bounty/switchProgramStatus',
    method: 'post',
    data
  })
}

export const deleteBountyProgram = (data) => {
  return service({
    url: '/bounty/deleteProgram',
    method: 'delete',
    data
  })
}
