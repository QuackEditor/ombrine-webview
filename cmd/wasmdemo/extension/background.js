"use strict";
const api = chrome;
api.action.onClicked.addListener(() => {
  api.tabs.create({url: api.runtime.getURL("index.html")});
});
