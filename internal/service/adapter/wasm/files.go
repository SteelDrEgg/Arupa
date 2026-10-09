package wasm

import (
	"context"

	"arupa/internal/service/files"
	pb "arupa/servicesdk/wasm/proto"
)

func filePosition(p *pb.FilePosition) *files.Position {
	if p == nil {
		return nil
	}
	return &files.Position{Base: int(p.GetBase()), Offset: p.GetOffset()}
}
func fileError(e *files.Error) *pb.FileError {
	if e == nil {
		return nil
	}
	return &pb.FileError{Code: pb.FileErrorCode(e.Code), Message: e.Message}
}
func fileInfo(i *files.Info) *pb.FileInfo {
	if i == nil {
		return nil
	}
	return &pb.FileInfo{Name: i.Name, Size: i.Size, IsDir: i.IsDir, ModifiedUnixNano: i.ModifiedUnixNano}
}
func fileInfos(in []files.Info) []*pb.FileInfo {
	out := make([]*pb.FileInfo, 0, len(in))
	for i := range in {
		out = append(out, fileInfo(&in[i]))
	}
	return out
}
func (h hostFunctions) ListVolumes(ctx context.Context, req *pb.ListVolumesRequest) (*pb.ListVolumesReply, error) {
	result := h.api.Files(ctx, files.Request{Op: "ListVolumes"})
	return &pb.ListVolumesReply{Names: result.Names, Error: fileError(result.Error)}, nil
}
func (h hostFunctions) OpenFile(ctx context.Context, req *pb.OpenFileRequest) (*pb.OpenFileReply, error) {
	result := h.api.Files(ctx, files.Request{Op: "OpenFile", Volume: req.GetVolume(), Path: req.GetPath(), Mode: int(req.GetMode())})
	return &pb.OpenFileReply{Handle: result.Handle, Error: fileError(result.Error)}, nil
}
func (h hostFunctions) ReadFile(ctx context.Context, req *pb.ReadFileRequest) (*pb.ReadFileReply, error) {
	result := h.api.Files(ctx, files.Request{Op: "ReadFile", Handle: req.GetHandle(), Position: filePosition(req.GetPosition()), Length: req.GetLength()})
	return &pb.ReadFileReply{Data: result.Data, Eof: result.EOF, Error: fileError(result.Error)}, nil
}
func (h hostFunctions) WriteFile(ctx context.Context, req *pb.WriteFileRequest) (*pb.WriteFileReply, error) {
	result := h.api.Files(ctx, files.Request{Op: "WriteFile", Handle: req.GetHandle(), Position: filePosition(req.GetPosition()), Data: req.GetData()})
	return &pb.WriteFileReply{Written: result.Written, Error: fileError(result.Error)}, nil
}
func (h hostFunctions) CloseFile(ctx context.Context, req *pb.CloseFileRequest) (*pb.FileOperationReply, error) {
	result := h.api.Files(ctx, files.Request{Op: "CloseFile", Handle: req.GetHandle()})
	return &pb.FileOperationReply{Error: fileError(result.Error)}, nil
}
func (h hostFunctions) StatFile(ctx context.Context, req *pb.StatFileRequest) (*pb.StatFileReply, error) {
	result := h.api.Files(ctx, files.Request{Op: "StatFile", Handle: req.GetHandle()})
	return &pb.StatFileReply{Info: fileInfo(result.Info), Error: fileError(result.Error)}, nil
}
func (h hostFunctions) ResizeFile(ctx context.Context, req *pb.ResizeFileRequest) (*pb.FileOperationReply, error) {
	result := h.api.Files(ctx, files.Request{Op: "ResizeFile", Handle: req.GetHandle(), Size: req.GetSize()})
	return &pb.FileOperationReply{Error: fileError(result.Error)}, nil
}
func (h hostFunctions) SyncFile(ctx context.Context, req *pb.SyncFileRequest) (*pb.FileOperationReply, error) {
	result := h.api.Files(ctx, files.Request{Op: "SyncFile", Handle: req.GetHandle()})
	return &pb.FileOperationReply{Error: fileError(result.Error)}, nil
}
func (h hostFunctions) StatPath(ctx context.Context, req *pb.StatPathRequest) (*pb.StatPathReply, error) {
	result := h.api.Files(ctx, files.Request{Op: "StatPath", Volume: req.GetVolume(), Path: req.GetPath()})
	return &pb.StatPathReply{Info: fileInfo(result.Info), Error: fileError(result.Error)}, nil
}
func (h hostFunctions) ReadDir(ctx context.Context, req *pb.ReadDirRequest) (*pb.ReadDirReply, error) {
	result := h.api.Files(ctx, files.Request{Op: "ReadDir", Volume: req.GetVolume(), Path: req.GetPath(), After: req.GetAfter(), Length: req.GetLimit()})
	return &pb.ReadDirReply{Entries: fileInfos(result.Entries), NextAfter: result.NextAfter, Error: fileError(result.Error)}, nil
}
func (h hostFunctions) Mkdir(ctx context.Context, req *pb.MkdirRequest) (*pb.FileOperationReply, error) {
	result := h.api.Files(ctx, files.Request{Op: "Mkdir", Volume: req.GetVolume(), Path: req.GetPath(), Parents: req.GetParents()})
	return &pb.FileOperationReply{Error: fileError(result.Error)}, nil
}
func (h hostFunctions) Remove(ctx context.Context, req *pb.RemoveRequest) (*pb.FileOperationReply, error) {
	result := h.api.Files(ctx, files.Request{Op: "Remove", Volume: req.GetVolume(), Path: req.GetPath()})
	return &pb.FileOperationReply{Error: fileError(result.Error)}, nil
}
func (h hostFunctions) Rename(ctx context.Context, req *pb.RenameRequest) (*pb.FileOperationReply, error) {
	result := h.api.Files(ctx, files.Request{Op: "Rename", Volume: req.GetVolume(), Path: req.GetOldPath(), NewPath: req.GetNewPath()})
	return &pb.FileOperationReply{Error: fileError(result.Error)}, nil
}
