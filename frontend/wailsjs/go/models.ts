export namespace ebbinghaus {
	
	export class StageInfo {
	    number: number;
	    interval: string;
	
	    static createFrom(source: any = {}) {
	        return new StageInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.number = source["number"];
	        this.interval = source["interval"];
	    }
	}

}

export namespace main {
	
	export class HotkeyConfig {
	    action: string;
	    label: string;
	    description: string;
	    accelerator: string;
	    defaultAccelerator: string;
	    registered: boolean;
	    error: string;
	
	    static createFrom(source: any = {}) {
	        return new HotkeyConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.action = source["action"];
	        this.label = source["label"];
	        this.description = source["description"];
	        this.accelerator = source["accelerator"];
	        this.defaultAccelerator = source["defaultAccelerator"];
	        this.registered = source["registered"];
	        this.error = source["error"];
	    }
	}
	export class AppSettings {
	    version: string;
	    autoStart: boolean;
	    doNotDisturb: boolean;
	    gameDetected: boolean;
	    hotkeys: HotkeyConfig[];
	
	    static createFrom(source: any = {}) {
	        return new AppSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.version = source["version"];
	        this.autoStart = source["autoStart"];
	        this.doNotDisturb = source["doNotDisturb"];
	        this.gameDetected = source["gameDetected"];
	        this.hotkeys = this.convertValues(source["hotkeys"], HotkeyConfig);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class ReviewOverview {
	    stages: ebbinghaus.StageInfo[];
	    totalWords: number;
	    masteredWords: number;
	    nextReviewAt: number;
	    dueWords: number;
	    petName: string;
	
	    static createFrom(source: any = {}) {
	        return new ReviewOverview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.stages = this.convertValues(source["stages"], ebbinghaus.StageInfo);
	        this.totalWords = source["totalWords"];
	        this.masteredWords = source["masteredWords"];
	        this.nextReviewAt = source["nextReviewAt"];
	        this.dueWords = source["dueWords"];
	        this.petName = source["petName"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class UpdateInfo {
	    currentVersion: string;
	    latestVersion: string;
	    latestTag: string;
	    hasUpdate: boolean;
	    releaseName: string;
	    releaseNotes: string;
	    releaseUrl: string;
	    publishedAt: string;
	    assetName: string;
	    assetSize: number;
	    digest: string;
	    downloadUrl: string;
	    downloaded: boolean;
	
	    static createFrom(source: any = {}) {
	        return new UpdateInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.currentVersion = source["currentVersion"];
	        this.latestVersion = source["latestVersion"];
	        this.latestTag = source["latestTag"];
	        this.hasUpdate = source["hasUpdate"];
	        this.releaseName = source["releaseName"];
	        this.releaseNotes = source["releaseNotes"];
	        this.releaseUrl = source["releaseUrl"];
	        this.publishedAt = source["publishedAt"];
	        this.assetName = source["assetName"];
	        this.assetSize = source["assetSize"];
	        this.digest = source["digest"];
	        this.downloadUrl = source["downloadUrl"];
	        this.downloaded = source["downloaded"];
	    }
	}
	export class WordForm {
	    originalWord: string;
	    word: string;
	    phonetic: string;
	    translation: string;
	    definition: string;
	    forms: string;
	    tags: string;
	
	    static createFrom(source: any = {}) {
	        return new WordForm(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.originalWord = source["originalWord"];
	        this.word = source["word"];
	        this.phonetic = source["phonetic"];
	        this.translation = source["translation"];
	        this.definition = source["definition"];
	        this.forms = source["forms"];
	        this.tags = source["tags"];
	    }
	}

}

export namespace scoring {
	
	export class Result {
	    correct: boolean;
	    quality: number;
	    matched: string;
	    userInput: string;
	    normalized: string;
	    matchType: string;
	
	    static createFrom(source: any = {}) {
	        return new Result(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.correct = source["correct"];
	        this.quality = source["quality"];
	        this.matched = source["matched"];
	        this.userInput = source["userInput"];
	        this.normalized = source["normalized"];
	        this.matchType = source["matchType"];
	    }
	}

}

export namespace storage {
	
	export class WordEntry {
	    word: string;
	    phonetic: string;
	    accepted: string[];
	    pos: string;
	    detail: string;
	    translation: string;
	    definition: string;
	    forms: string;
	    tags: string;
	
	    static createFrom(source: any = {}) {
	        return new WordEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.word = source["word"];
	        this.phonetic = source["phonetic"];
	        this.accepted = source["accepted"];
	        this.pos = source["pos"];
	        this.detail = source["detail"];
	        this.translation = source["translation"];
	        this.definition = source["definition"];
	        this.forms = source["forms"];
	        this.tags = source["tags"];
	    }
	}
	export class WordItem {
	    word: string;
	    phonetic: string;
	    accepted: string[];
	    pos: string;
	    detail: string;
	    translation: string;
	    definition: string;
	    forms: string;
	    tags: string;
	    dueAt: number;
	    mastery: number;
	    stage: number;
	    masteryLabel: string;
	    nextReviewDisplay: number;
	
	    static createFrom(source: any = {}) {
	        return new WordItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.word = source["word"];
	        this.phonetic = source["phonetic"];
	        this.accepted = source["accepted"];
	        this.pos = source["pos"];
	        this.detail = source["detail"];
	        this.translation = source["translation"];
	        this.definition = source["definition"];
	        this.forms = source["forms"];
	        this.tags = source["tags"];
	        this.dueAt = source["dueAt"];
	        this.mastery = source["mastery"];
	        this.stage = source["stage"];
	        this.masteryLabel = source["masteryLabel"];
	        this.nextReviewDisplay = source["nextReviewDisplay"];
	    }
	}
	export class WordPage {
	    items: WordItem[];
	    total: number;
	    page: number;
	    pageSize: number;
	    totalPages: number;
	
	    static createFrom(source: any = {}) {
	        return new WordPage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.items = this.convertValues(source["items"], WordItem);
	        this.total = source["total"];
	        this.page = source["page"];
	        this.pageSize = source["pageSize"];
	        this.totalPages = source["totalPages"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

